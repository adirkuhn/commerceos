package finoverview_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appassets "github.com/adirkuhn/commerceos/application/assets"
	"github.com/adirkuhn/commerceos/application/finoverview"
	appposting "github.com/adirkuhn/commerceos/application/posting"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	appstockbooks "github.com/adirkuhn/commerceos/application/stockbooks"
	appvat "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func ymd(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// 23:30 UTC on 4 Dec 2026 is 5 Dec in Amsterdam.
var now = time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC)
var today = ymd(2026, 12, 5)

func ctxAs(role tenant.Role) context.Context {
	c := tenant.WithTenantID(context.Background(), "11111111-1111-1111-1111-111111111111")
	return tenant.WithRole(c, role)
}

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 5; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type shop struct{}

func (shop) Get(context.Context) (*settings.TenantSettings, error) {
	return &settings.TenantSettings{Timezone: "Europe/Amsterdam", DefaultCurrency: "EUR"}, nil
}

type reports struct {
	flowRange  statements.Range
	ageDates   []time.Time
	plRanges   []statements.Range
	failAgeing bool
}

func (r *reports) CashFlow(_ context.Context, rg statements.Range) (statements.CashFlow, error) {
	r.flowRange = rg
	return statements.CashFlow{Range: rg, Accounts: []statements.CashAccount{
		{AccountID: "led-bank", Name: "Bank (ledger)", Closing: 125000},
		{AccountID: "led-cash", Name: "Cash", Closing: 5000},
	}, Total: statements.CashAccount{Closing: 130000}}, nil
}

func (r *reports) Ageing(_ context.Context, side appstatements.Side, date time.Time) (statements.Ageing, error) {
	r.ageDates = append(r.ageDates, date)
	if side == appstatements.Creditors && r.failAgeing {
		return statements.Ageing{}, errors.New("boom")
	}
	due := func(d time.Time) *time.Time { return &d }
	return statements.Ageing{Date: date, Total: 30000, Parties: []statements.PartyAgeing{{Items: []statements.AgedItem{
		{OpenItem: statements.OpenItem{Open: 10000, DueDate: due(ymd(2026, 11, 1))}},
		{OpenItem: statements.OpenItem{Open: 15000, DueDate: due(today)}},
		{OpenItem: statements.OpenItem{Open: 5000}},
	}}}}, nil
}

func (r *reports) ProfitAndLoss(_ context.Context, ranges []statements.Range) (statements.ProfitAndLoss, error) {
	r.plRanges = ranges
	return statements.ProfitAndLoss{Ranges: r.plRanges, Result: []int64{40000, 30000}, Sections: []statements.Section{
		{Type: ledger.Revenue, Totals: []int64{90000, 70000}},
		{Type: ledger.Expenses, Totals: []int64{50000, 40000}},
	}}, nil
}

type vat struct{}

func (vat) Due(_ context.Context, d time.Time) (*appvat.DueReturn, error) {
	return &appvat.DueReturn{Summary: appvat.Summary{Period: vatreturn.Period{ID: "q4"}, Status: appvat.Open}, Deadline: ymd(2027, 1, 31)}, nil
}
func (vat) DueOSS(context.Context, time.Time) (*appvat.DueOSSQuarter, error) { return nil, nil }

type bank struct{}

func (bank) ListAccounts(context.Context) ([]banking.Summary, error) {
	led := "led-bank"
	at := ymd(2026, 12, 3)
	return []banking.Summary{{Account: banking.Account{ID: "fin-1", Name: "Main account", Kind: banking.KindBank, LedgerAccountID: &led}, LastImportAt: &at}}, nil
}
func (bank) ListTransactions(_ context.Context, f banking.Filter) ([]banking.Transaction, int, error) {
	if f.State != "open" {
		return nil, 0, errors.New("expected open transactions")
	}
	return nil, 7, nil
}

type posting struct{ ledger bool }

func (p posting) Status(context.Context) (appposting.Status, error) {
	return appposting.Status{Ledger: p.ledger, Problems: 2}, nil
}

type stock struct{ on bool }

func (s stock) Get(context.Context) (appstockbooks.Settings, error) {
	out := appstockbooks.Settings{Ledger: true, Accounts: map[ledger.Role]appstockbooks.Account{}}
	if s.on {
		out.From = &today
	}
	return out, nil
}

type assets struct{}

func (assets) Accounts(context.Context) (appassets.Accounts, error) {
	return appassets.Accounts{Ledger: true, Roles: map[ledger.Role]appassets.Account{}}, nil
}

type counts struct {
	assets int
	years  []periods.Year
}

func (c counts) Years(context.Context) ([]periods.Year, error) { return c.years, nil }

func (counts) DraftIncoming(context.Context) (int, error) { return 3, nil }
func (counts) RulePaymentFailed(context.Context) (int, error) { return 2, nil }
func (c counts) FixedAssets(context.Context) (int, error) { return c.assets, nil }

func service(t *testing.T, r *reports, p posting, s stock, c counts) *finoverview.Service {
	return finoverview.NewService(finoverview.Deps{DB: mockDB(t), Settings: shop{}, Reports: r, VAT: vat{}, Bank: bank{},
		Posting: p, Stock: s, Assets: assets{}, Counts: c, Now: func() time.Time { return now }})
}

func TestGet_for_owners_and_admins_only(t *testing.T) {
	_, err := service(t, &reports{}, posting{ledger: true}, stock{}, counts{}).Get(ctxAs(tenant.RoleCustomerUser))
	assert.ErrorIs(t, err, finoverview.ErrAdminOnly)
}

func TestGet_figures_on_the_shops_day(t *testing.T) {
	r := &reports{}
	got, err := service(t, r, posting{ledger: true}, stock{}, counts{}).Get(ctxAs(tenant.RoleCustomerOwner))
	require.NoError(t, err)

	assert.Equal(t, today, got.Today, "the shop's timezone decides the day")
	assert.Equal(t, "EUR", got.Currency)
	assert.True(t, got.Ledger)
	assert.Empty(t, got.Unavailable)

	assert.Equal(t, statements.Range{From: today, To: today}, r.flowRange)
	require.NotNil(t, got.Cash)
	assert.Equal(t, int64(130000), got.Cash.TotalMinor)
	require.Len(t, got.Cash.Accounts, 2)
	assert.Equal(t, "Main account", got.Cash.Accounts[0].Name, "the financial account's name")
	assert.Equal(t, "fin-1", got.Cash.Accounts[0].FinancialAccountID)
	assert.Equal(t, ymd(2026, 12, 3), *got.Cash.Accounts[0].LastImportAt)
	assert.Equal(t, "Cash", got.Cash.Accounts[1].Name, "a ledger account without a financial account")

	require.NotNil(t, got.Receivables)
	assert.Equal(t, finoverview.Open{TotalMinor: 30000, OverdueMinor: 10000, Documents: 3, Overdue: 1}, *got.Receivables,
		"due today is not overdue yet; no due date is never overdue")
	assert.Equal(t, []time.Time{today, today}, r.ageDates)

	require.NotNil(t, got.VAT)
	assert.Equal(t, "q4", got.VAT.Period.ID)
	assert.Nil(t, got.OSS)

	require.NotNil(t, got.Profit)
	assert.Equal(t, statements.Range{From: ymd(2026, 1, 1), To: today}, got.Profit.Range)
	assert.Equal(t, statements.Range{From: ymd(2025, 1, 1), To: ymd(2025, 12, 5)}, got.Profit.Compare)
	assert.Equal(t, int64(40000), got.Profit.ResultMinor)
	assert.Equal(t, int64(30000), got.Profit.CompareResult)
	assert.Equal(t, int64(90000), got.Profit.RevenueMinor)
	assert.Equal(t, int64(70000), got.Profit.CompareRevenue)

	require.NotNil(t, got.Attention)
	assert.Equal(t, finoverview.Attention{PostingProblems: 2, OpenTransactions: 7, DraftDocuments: 3, RulePaymentFailed: 2, MissingRoles: []finoverview.MissingRole{}}, *got.Attention)
}

func TestGet_without_a_chart_shows_only_attention(t *testing.T) {
	got, err := service(t, &reports{}, posting{ledger: false}, stock{on: true}, counts{assets: 1}).Get(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)
	assert.False(t, got.Ledger)
	assert.Nil(t, got.Cash)
	assert.Nil(t, got.VAT)
	assert.Nil(t, got.Profit)
	require.NotNil(t, got.Attention)
	assert.Equal(t, 7, got.Attention.OpenTransactions)
	assert.Empty(t, got.Attention.MissingRoles, "roles only count once there is a chart")
}

func TestGet_names_missing_roles(t *testing.T) {
	got, err := service(t, &reports{}, posting{ledger: true}, stock{on: true}, counts{assets: 2}).Get(ctxAs(tenant.RoleCustomerOwner))
	require.NoError(t, err)
	assert.Equal(t, []finoverview.MissingRole{finoverview.MissingStock, finoverview.MissingAssets}, got.Attention.MissingRoles)
}

func TestGet_a_failing_part_is_left_out(t *testing.T) {
	got, err := service(t, &reports{failAgeing: true}, posting{ledger: true}, stock{}, counts{}).Get(ctxAs(tenant.RoleCustomerOwner))
	require.NoError(t, err)
	assert.Nil(t, got.Payables)
	assert.NotNil(t, got.Receivables)
	assert.Equal(t, []finoverview.Section{finoverview.SectionPayables}, got.Unavailable)
}

func TestYearToDate_leap_day(t *testing.T) {
	this, last := finoverview.YearToDate(ymd(2028, 2, 29), nil)
	assert.Equal(t, ymd(2028, 1, 1), this.From)
	assert.Equal(t, ymd(2027, 2, 28), last.To)
	assert.Equal(t, ymd(2027, 1, 1), last.From)
}

func TestYearToDate_from_the_financial_years_start(t *testing.T) {
	years := []periods.Year{{ID: "y", Start: ymd(2025, 7, 1), End: ymd(2026, 6, 30)}}
	this, last := finoverview.YearToDate(ymd(2026, 3, 10), years)
	assert.Equal(t, statements.Range{From: ymd(2025, 7, 1), To: ymd(2026, 3, 10)}, this)
	assert.Equal(t, statements.Range{From: ymd(2024, 7, 1), To: ymd(2025, 3, 10)}, last)
}

func TestGet_profit_follows_a_non_calendar_year(t *testing.T) {
	c := counts{years: []periods.Year{{ID: "y", Start: ymd(2026, 7, 1), End: ymd(2027, 6, 30)}}}
	got, err := service(t, &reports{}, posting{ledger: true}, stock{}, c).Get(ctxAs(tenant.RoleCustomerOwner))
	require.NoError(t, err)
	require.NotNil(t, got.Profit)
	assert.Equal(t, ymd(2026, 7, 1), got.Profit.Range.From)
}
