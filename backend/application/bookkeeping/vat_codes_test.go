package bookkeeping_test

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/locale"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

var errBoom = errors.New("boom")

type stubVATRepo struct {
	codes           []vat.Code
	created         []vat.Code
	defaultsSet     []string
	err             error
}

func (s *stubVATRepo) SetDefault(_ context.Context, id string) error {
	s.defaultsSet = append(s.defaultsSet, id)
	for i := range s.codes {
		s.codes[i].IsDefault = id != "" && s.codes[i].ID == id
	}
	return nil
}

func (s *stubVATRepo) List(context.Context) ([]vat.Code, error) { return s.codes, s.err }
func (s *stubVATRepo) CreateAll(_ context.Context, codes []vat.Code) error {
	if s.err != nil {
		return s.err
	}
	s.created = append(s.created, codes...)
	s.codes = append(s.codes, codes...)
	return nil
}

type stubSettings struct {
	s     settingsDomain.TenantSettings
	saved *settingsDomain.TenantSettings
}

func (s *stubSettings) Get(context.Context) (*settingsDomain.TenantSettings, error) {
	c := s.s
	return &c, nil
}
func (s *stubSettings) Upsert(_ context.Context, x *settingsDomain.TenantSettings) error {
	c := *x
	s.saved, s.s = &c, c
	return nil
}

type stubProfiles struct{ country string }

func (s stubProfiles) Get(context.Context) (*settingsDomain.CompanyProfile, error) {
	return &settingsDomain.CompanyProfile{Address: settingsDomain.CompanyAddress{Country: s.country}}, nil
}
func (stubProfiles) Upsert(context.Context, *settingsDomain.CompanyProfile) error { return nil }

func noProfile() stubProfiles { return stubProfiles{} }

func dutchShop() *stubSettings {
	return &stubSettings{s: settingsDomain.TenantSettings{DefaultTaxCountry: "NL", Language: locale.Dutch}}
}

// txCtx is a context inside a shop's transaction, as the module switch
// gives a starter.
func txCtx(t *testing.T) context.Context {
	t.Helper()
	ctx := tenant.WithTenantID(context.Background(), "11111111-1111-1111-1111-111111111111")
	return txctx.WithTx(ctx, newMockGormDB(t))
}

func newMockGormDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.ExpectBegin()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func TestVATCodeStarter_seedsTheShopsCountryInItsLanguage(t *testing.T) {
	repo := &stubVATRepo{}
	outbox := &eventrecordtest.Outbox{}
	starter := appbookkeeping.NewVATCodeStarter(repo, dutchShop(), noProfile(), outbox)

	require.NoError(t, starter.Start(txCtx(t)))

	require.Len(t, repo.created, len(vat.SeedFor("NL", "nl")))
	assert.Equal(t, "21% btw", repo.created[0].Name)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", repo.created[0].TenantID)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.vat_codes.seeded", e.Subject)
	assert.Equal(t, map[string]any{"country": "NL", "count": float64(len(repo.created))}, e.Data())
}

func TestVATCodeStarter_keepsCodesAShopAlreadyHas(t *testing.T) {
	repo := &stubVATRepo{codes: []vat.Code{{Name: "21% VAT"}}}
	outbox := &eventrecordtest.Outbox{}

	require.NoError(t, appbookkeeping.NewVATCodeStarter(repo, dutchShop(), noProfile(), outbox).Start(txCtx(t)))

	assert.Empty(t, repo.created)
	assert.Empty(t, outbox.Events)
}

func TestVATCodeStarter_aCountryWithoutCodesStartsEmpty(t *testing.T) {
	repo := &stubVATRepo{}
	outbox := &eventrecordtest.Outbox{}
	shop := &stubSettings{s: settingsDomain.TenantSettings{DefaultTaxCountry: "DE", Language: locale.English}}

	require.NoError(t, appbookkeeping.NewVATCodeStarter(repo, shop, noProfile(), outbox).Start(txCtx(t)))

	assert.Empty(t, repo.created)
	assert.Empty(t, outbox.Events)
}

func TestVATCodeStarter_withoutATaxCountryUsesTheCompanyAddress(t *testing.T) {
	repo := &stubVATRepo{}
	shop := &stubSettings{s: settingsDomain.TenantSettings{Language: locale.English}}

	require.NoError(t, appbookkeeping.NewVATCodeStarter(repo, shop, stubProfiles{country: "NL"}, &eventrecordtest.Outbox{}).Start(txCtx(t)))

	assert.Equal(t, "21% VAT", repo.created[0].Name)
}

func TestVATCodeStarter_repoError(t *testing.T) {
	err := appbookkeeping.NewVATCodeStarter(&stubVATRepo{err: errBoom}, dutchShop(), noProfile(), &eventrecordtest.Outbox{}).Start(txCtx(t))

	assert.ErrorIs(t, err, errBoom)
}

func TestListVATCodes(t *testing.T) {
	repo := &stubVATRepo{codes: vat.SeedFor("NL", "en")}

	got, err := appbookkeeping.NewListVATCodesUseCase(newMockGormDB(t), repo).Execute(tenant.WithTenantID(context.Background(), "11111111-1111-1111-1111-111111111111"))

	require.NoError(t, err)
	assert.Len(t, got, len(repo.codes))
}
