package bookkeeping_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubLedger struct {
	accounts []ledger.Account
	err      error
}

func (s *stubLedger) List(context.Context) ([]ledger.Account, error) { return s.accounts, s.err }
func (s *stubLedger) CreateAll(_ context.Context, a []ledger.Account) error {
	if s.err != nil {
		return s.err
	}
	s.accounts = append(s.accounts, a...)
	return nil
}

type stubSetups struct{ setup *ledger.Setup }

func (s *stubSetups) Get(context.Context) (*ledger.Setup, error) { return s.setup, nil }
func (s *stubSetups) Save(_ context.Context, x ledger.Setup) error {
	s.setup = &x
	return nil
}

func shopCtx() context.Context {
	return tenant.WithTenantID(context.Background(), "11111111-1111-1111-1111-111111111111")
}

func TestGetChart_OffersTheShopsCountrySchemes(t *testing.T) {
	uc := appbookkeeping.NewGetChartUseCase(newMockGormDB(t), &stubSetups{}, dutchShop(), noProfile())

	got, err := uc.Execute(shopCtx())

	require.NoError(t, err)
	assert.Nil(t, got.Setup)
	require.Len(t, got.Schemes, 1)
	assert.Equal(t, chartscheme.DutchRGS, got.Schemes[0].ID)
}

func TestGetChart_SaysHowItWasSetUp(t *testing.T) {
	setup := &ledger.Setup{Scheme: chartscheme.DutchRGS, SetUpAt: time.Now()}
	got, err := appbookkeeping.NewGetChartUseCase(newMockGormDB(t), &stubSetups{setup: setup}, dutchShop(), noProfile()).Execute(shopCtx())

	require.NoError(t, err)
	assert.Equal(t, setup, got.Setup)
}

func TestGetChart_WithoutATaxCountryUsesTheCompanyAddress(t *testing.T) {
	shop := &stubSettings{}
	got, err := appbookkeeping.NewGetChartUseCase(newMockGormDB(t), &stubSetups{}, shop, stubProfiles{country: "NL"}).Execute(shopCtx())

	require.NoError(t, err)
	require.Len(t, got.Schemes, 1)
}

func TestSetUpChart_CreatesThePlannedAccountsAndRecordsIt(t *testing.T) {
	accounts, setups, outbox := &stubLedger{}, &stubSetups{}, &eventrecordtest.Outbox{}
	uc := appbookkeeping.NewSetUpChartUseCase(newMockGormDB(t), accounts, setups, dutchShop(), outbox)

	got, err := uc.Execute(shopCtx(), chartscheme.DutchRGS, []string{"WBedKan"})

	require.NoError(t, err)
	want, _ := ledger.Plan(chartscheme.DutchRGS, []string{"WBedKan"}, "nl")
	assert.Len(t, got, len(want))
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", accounts.accounts[0].TenantID)
	require.NotNil(t, setups.setup)
	assert.Equal(t, chartscheme.DutchRGS, setups.setup.Scheme)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.chart.set_up", e.Subject)
	assert.Equal(t, map[string]any{"scheme": chartscheme.DutchRGS, "sections": []any{"WBedKan"}, "accounts": float64(len(want))}, e.Data())
}

func TestSetUpChart_EmptyChartNamesFollowTheShopLanguage(t *testing.T) {
	accounts := &stubLedger{}
	uc := appbookkeeping.NewSetUpChartUseCase(newMockGormDB(t), accounts, &stubSetups{}, dutchShop(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), "", nil)

	require.NoError(t, err)
	names := map[ledger.Role]string{}
	for _, a := range accounts.accounts {
		names[a.Role] = a.Name
	}
	assert.Equal(t, "Debiteuren", names[ledger.RoleDebtors])
}

func TestSetUpChart_OnlyOnce(t *testing.T) {
	accounts := &stubLedger{}
	uc := appbookkeeping.NewSetUpChartUseCase(newMockGormDB(t), accounts, &stubSetups{setup: &ledger.Setup{}}, dutchShop(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), "", nil)

	assert.ErrorIs(t, err, ledger.ErrAlreadySetUp)
	assert.Empty(t, accounts.accounts)
}

func TestSetUpChart_RejectsUnknownSections(t *testing.T) {
	uc := appbookkeeping.NewSetUpChartUseCase(newMockGormDB(t), &stubLedger{}, &stubSetups{}, dutchShop(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), chartscheme.DutchRGS, []string{"WNope"})

	assert.ErrorIs(t, err, ledger.ErrUnknownSection)
}

func TestListLedgerAccounts(t *testing.T) {
	plan, _ := ledger.Plan("", nil, "en")
	got, err := appbookkeeping.NewListLedgerAccountsUseCase(newMockGormDB(t), &stubLedger{accounts: plan}).Execute(shopCtx())

	require.NoError(t, err)
	assert.Len(t, got, len(plan))
}
