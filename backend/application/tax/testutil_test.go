package tax_test

import (
	"context"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// newMockGormDB returns a *gorm.DB backed by sqlmock, wired to satisfy
// however many tenant.WithTenant Begin/set_config/Commit sequences the test
// needs -- same pattern as application/channels' use-case tests. n is the
// number of separate tenant.WithTenant calls the use case under test makes.
func newMockGormDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)

	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}

	return gormDB
}

// stubVATCodes is the shop's VAT codes: "code-1" (21% sales, the
// default) and "purchase-1".
type stubVATCodes struct {
	codes []vat.Code
	err   error
}

func newStubVATCodes() *stubVATCodes {
	return &stubVATCodes{codes: []vat.Code{
		{ID: "code-1", Kind: vat.Sales, RateBasisPoints: 2100, Active: true, IsDefault: true},
		{ID: "purchase-1", Kind: vat.Purchase, RateBasisPoints: 2100, Active: true},
	}}
}

func (s *stubVATCodes) List(context.Context) ([]vat.Code, error)    { return s.codes, s.err }
func (s *stubVATCodes) CreateAll(context.Context, []vat.Code) error { return nil }

type stubExternalTaxClassLinkRepo struct {
	upserted  []taxDomain.ExternalTaxClassLink
	upsertErr error

	findResult *taxDomain.ExternalTaxClassLink
	findErr    error

	list    []taxDomain.ExternalTaxClassLink
	listErr error

	deleted   []string
	deleteErr error
}

func (s *stubExternalTaxClassLinkRepo) Upsert(_ context.Context, l *taxDomain.ExternalTaxClassLink) error {
	if s.upsertErr != nil {
		return s.upsertErr
	}
	if l.ID == "" {
		l.ID = "link-1"
	}
	s.upserted = append(s.upserted, *l)
	return nil
}
func (s *stubExternalTaxClassLinkRepo) FindByID(_ context.Context, _ string) (*taxDomain.ExternalTaxClassLink, error) {
	return s.findResult, s.findErr
}
func (s *stubExternalTaxClassLinkRepo) FindByProviderAndSlug(_ context.Context, _, _ string) (*taxDomain.ExternalTaxClassLink, error) {
	return s.findResult, s.findErr
}
func (s *stubExternalTaxClassLinkRepo) List(_ context.Context) ([]taxDomain.ExternalTaxClassLink, error) {
	return s.list, s.listErr
}
func (s *stubExternalTaxClassLinkRepo) Delete(_ context.Context, id string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	s.deleted = append(s.deleted, id)
	return nil
}
