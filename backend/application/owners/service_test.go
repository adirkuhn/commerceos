package owners_test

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

	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func ctx() context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerOwner)
}

func anyTx(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 200; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// --- fakes ---

type store struct {
	form     owners.LegalForm
	partners []owners.Partner
	splits   map[string]owners.Split
	err      error
}

func (s *store) LegalForm(context.Context) (owners.LegalForm, error) { return s.form, s.err }
func (s *store) SetLegalForm(_ context.Context, f owners.LegalForm) error {
	s.form = f
	return nil
}
func (s *store) Partners(context.Context) ([]owners.Partner, error) { return s.partners, s.err }
func (s *store) Partner(_ context.Context, id string) (owners.Partner, error) {
	for _, p := range s.partners {
		if p.ID == id {
			return p, nil
		}
	}
	return owners.Partner{}, owners.ErrPartnerNotFound
}
func (s *store) CreatePartner(_ context.Context, p *owners.Partner) error {
	p.ID = "p" + string(rune('0'+p.Number))
	s.partners = append(s.partners, *p)
	return nil
}
func (s *store) UpdatePartner(_ context.Context, p owners.Partner) error {
	for i := range s.partners {
		if s.partners[i].ID == p.ID {
			s.partners[i] = p
		}
	}
	return nil
}
func (s *store) Split(_ context.Context, id string) (owners.Split, error) { return s.splits[id], nil }
func (s *store) SetSplit(_ context.Context, sp owners.Split) error {
	if s.splits == nil {
		s.splits = map[string]owners.Split{}
	}
	s.splits[sp.YearID] = sp
	return nil
}

type chart struct {
	accounts []ledger.Account
	created  []ledger.Account
}

func (c *chart) List(context.Context) ([]ledger.Account, error) { return c.accounts, nil }
func (c *chart) CreateAll(_ context.Context, as []ledger.Account) error {
	for i := range as {
		as[i].ID = "new-" + as[i].Code
	}
	c.created = append(c.created, as...)
	c.accounts = append(c.accounts, as...)
	return nil
}

type years struct {
	years []periods.Year
	pl    []periods.AccountBalance
}

func (y *years) Years(context.Context) ([]periods.Year, error) { return y.years, nil }
func (y *years) ProfitAndLoss(context.Context, time.Time, time.Time) ([]periods.AccountBalance, error) {
	return y.pl, nil
}

type balances struct {
	on map[string][]journal.Balance // by date
}

func (b *balances) BalancesOn(_ context.Context, dates []time.Time) ([][]journal.Balance, error) {
	return [][]journal.Balance{b.on[dates[0].Format(time.DateOnly)]}, nil
}

type outbox struct{ subjects []string }

func (o *outbox) Enqueue(_ context.Context, subject, _ string, _ []byte, _ time.Time) error {
	o.subjects = append(o.subjects, subject)
	return nil
}

var y2025 = periods.Year{ID: "y25", Start: date("2025-01-01"), End: date("2025-12-31")}

func date(s string) time.Time {
	d, _ := time.Parse(time.DateOnly, s)
	return d
}

type world struct {
	svc   *appowners.Service
	store *store
	chart *chart
	years *years
	bal   *balances
	out   *outbox
}

func newWorld(t *testing.T) *world {
	w := &world{
		store: &store{form: owners.VOF},
		chart: &chart{accounts: []ledger.Account{{ID: "result", Code: "0900", Role: ledger.RoleResult, Type: ledger.Equity}}},
		years: &years{years: []periods.Year{y2025}},
		bal:   &balances{on: map[string][]journal.Balance{}},
		out:   &outbox{},
	}
	w.svc = appowners.NewService(appowners.Deps{DB: anyTx(t), Store: w.store, Chart: w.chart, Years: w.years, Balances: w.bal, Outbox: w.out,
		Now: func() time.Time { return date("2026-01-10") }})
	return w
}

func (w *world) twoPartners() {
	w.store.partners = []owners.Partner{
		{ID: "a", Number: 1, Name: "Anna", CapitalAccountID: "cap-a", DepositsAccountID: "dep-a", WithdrawalsAccountID: "wd-a"},
		{ID: "b", Number: 2, Name: "Bo", CapitalAccountID: "cap-b", DepositsAccountID: "dep-b", WithdrawalsAccountID: "wd-b"},
	}
}

// --- legal form ---

func TestSetLegalForm(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.svc.SetLegalForm(ctx(), owners.BV))
	assert.Equal(t, owners.BV, w.store.form)
	assert.Equal(t, []string{"bookkeeping.legal_form.changed"}, w.out.subjects)

	require.NoError(t, w.svc.SetLegalForm(ctx(), owners.BV))
	assert.Len(t, w.out.subjects, 1, "no change, no event")
	assert.ErrorIs(t, w.svc.SetLegalForm(ctx(), "nv"), owners.ErrLegalFormInvalid)

	got, err := w.svc.LegalForm(ctx())
	require.NoError(t, err)
	assert.Equal(t, owners.BV, got)
}

// --- partners ---

func TestCreatePartner_adds_the_accounts_of_its_RGS_heading(t *testing.T) {
	w := newWorld(t)
	p, err := w.svc.CreatePartner(ctx(), owners.Draft{Name: "Anna"})
	require.NoError(t, err)

	assert.Equal(t, 1, p.Number)
	require.Len(t, w.chart.created, 3)
	assert.Equal(t, ledger.Account{ID: "new-0510", TenantID: tenantID, Code: "0510", Name: "Kapitaal Anna", Type: ledger.Equity, Taxonomy: "BEivKapOnd", Position: w.chart.created[0].Position}, w.chart.created[0])
	assert.Equal(t, "BEivKapPrs", w.chart.created[1].Taxonomy)
	assert.Equal(t, "Privéopnamen Anna", w.chart.created[2].Name)
	assert.Equal(t, "new-0510", p.CapitalAccountID)
	assert.Equal(t, "new-0511", p.DepositsAccountID)
	assert.Equal(t, "new-0512", p.WithdrawalsAccountID)
	assert.Equal(t, []string{"bookkeeping.ledger_account.created", "bookkeeping.ledger_account.created",
		"bookkeeping.ledger_account.created", "bookkeeping.partner.created"}, w.out.subjects)
}

func TestCreatePartner_takes_the_charts_own_accounts_and_a_free_code(t *testing.T) {
	w := newWorld(t)
	w.chart.accounts = append(w.chart.accounts,
		ledger.Account{ID: "mb-cap2", Code: "0600", Taxonomy: "BEivKa2Ond", Type: ledger.Equity},
		ledger.Account{ID: "x", Code: "0521", Type: ledger.Equity})
	w.store.partners = []owners.Partner{{ID: "a", Number: 1, Name: "Anna"}}

	p, err := w.svc.CreatePartner(ctx(), owners.Draft{Name: "Bo"})
	require.NoError(t, err)

	assert.Equal(t, 2, p.Number)
	assert.Equal(t, "mb-cap2", p.CapitalAccountID)
	require.Len(t, w.chart.created, 2)
	assert.Equal(t, "0521a", w.chart.created[0].Code)
	assert.Equal(t, "0522", w.chart.created[1].Code)
}

func TestCreatePartner_refused(t *testing.T) {
	w := newWorld(t)
	w.store.form = owners.BV
	_, err := w.svc.CreatePartner(ctx(), owners.Draft{Name: "Anna"})
	assert.ErrorIs(t, err, owners.ErrNoPartners)

	w.store.form = owners.Eenmanszaak
	w.store.partners = []owners.Partner{{ID: "a", Number: 1, Name: "Anna"}}
	_, err = w.svc.CreatePartner(ctx(), owners.Draft{Name: "Bo"})
	assert.ErrorIs(t, err, owners.ErrTooManyPartners)

	w.store.form, w.store.partners = owners.VOF, nil
	_, err = w.svc.CreatePartner(ctx(), owners.Draft{Name: " "})
	assert.ErrorIs(t, err, owners.ErrPartnerNameRequired)

	w.chart.accounts = nil
	_, err = w.svc.CreatePartner(ctx(), owners.Draft{Name: "Anna"})
	assert.ErrorIs(t, err, ledger.ErrNotSetUp)

	w.store.err = errors.New("db down")
	_, err = w.svc.CreatePartner(ctx(), owners.Draft{Name: "Anna"})
	assert.ErrorContains(t, err, "db down")
}

func TestUpdateAndArchivePartner(t *testing.T) {
	w := newWorld(t)
	w.twoPartners()
	name := "Anna V."
	got, err := w.svc.UpdatePartner(ctx(), "a", owners.Change{Name: &name})
	require.NoError(t, err)
	assert.Equal(t, "Anna V.", got.Name)

	_, err = w.svc.UpdatePartner(ctx(), "zz", owners.Change{Name: &name})
	assert.ErrorIs(t, err, owners.ErrPartnerNotFound)

	got, err = w.svc.ArchivePartner(ctx(), "b")
	require.NoError(t, err)
	assert.NotNil(t, got.ArchivedAt)
	_, err = w.svc.ArchivePartner(ctx(), "b")
	require.NoError(t, err)
	assert.Equal(t, []string{"bookkeeping.partner.updated", "bookkeeping.partner.archived"}, w.out.subjects)

	list, err := w.svc.Partners(ctx())
	require.NoError(t, err)
	assert.Len(t, list, 2)
	one, err := w.svc.Partner(ctx(), "a")
	require.NoError(t, err)
	assert.Equal(t, "Anna V.", one.Name)
}

// --- split ---

func TestSetSplit_and_its_preview(t *testing.T) {
	w := newWorld(t)
	w.twoPartners()
	w.years.pl = []periods.AccountBalance{{AccountID: "sales", BalanceMinor: -10_000}, {AccountID: "costs", BalanceMinor: 4_000}}
	w.bal.on["2024-12-31"] = []journal.Balance{{AccountID: "cap-a", CreditMinor: 20_000}}

	got, err := w.svc.SetSplit(ctx(), "y25", []owners.Share{
		{PartnerID: "a", InterestBasisPoints: 1000, ShareBasisPoints: 5000},
		{PartnerID: "b", ShareBasisPoints: 5000},
	})
	require.NoError(t, err)
	assert.True(t, got.Set)
	assert.NoError(t, got.Problem)
	assert.Equal(t, int64(6_000), got.ResultMinor)
	assert.Equal(t, int64(20_000), got.CapitalAtStart["a"])
	assert.Equal(t, int64(2_000+2_000), got.Allocations[0].TotalMinor)
	assert.Equal(t, int64(2_000), got.Allocations[1].TotalMinor)
	assert.Equal(t, []string{"bookkeeping.profit_split.set"}, w.out.subjects)
}

func TestSetSplit_refused(t *testing.T) {
	w := newWorld(t)
	w.twoPartners()
	_, err := w.svc.SetSplit(ctx(), "y25", []owners.Share{{PartnerID: "a", ShareBasisPoints: 10000}})
	assert.ErrorIs(t, err, owners.ErrSplitPartners)
	_, err = w.svc.SetSplit(ctx(), "nope", nil)
	assert.ErrorIs(t, err, periods.ErrYearNotFound)

	closed := date("2026-01-05")
	w.years.years[0].ClosedAt = &closed
	_, err = w.svc.SetSplit(ctx(), "y25", nil)
	assert.ErrorIs(t, err, owners.ErrYearClosed)
	w.years.years[0].ClosedAt = nil

	w.store.form = owners.BV
	_, err = w.svc.SetSplit(ctx(), "y25", nil)
	assert.ErrorIs(t, err, owners.ErrNoPartners)
}

func TestSplit_problems(t *testing.T) {
	w := newWorld(t)
	got, err := w.svc.Split(ctx(), "y25")
	require.NoError(t, err)
	assert.ErrorIs(t, got.Problem, owners.ErrNoPartners)

	w.twoPartners()
	got, err = w.svc.Split(ctx(), "y25")
	require.NoError(t, err)
	assert.ErrorIs(t, got.Problem, owners.ErrSplitMissing)
	assert.Empty(t, got.Allocations)

	// A partner who joined after the year is not in it: one left takes all.
	late := date("2026-03-01")
	w.store.partners[1].JoinedOn = &late
	got, err = w.svc.Split(ctx(), "y25")
	require.NoError(t, err)
	assert.NoError(t, got.Problem)
	assert.False(t, got.Set)
	assert.Equal(t, "a", got.Allocations[0].PartnerID)

	w.store.form = owners.BV
	got, err = w.svc.Split(ctx(), "y25")
	require.NoError(t, err)
	assert.Nil(t, got.Problem)
	assert.Empty(t, got.Partners)
}

// A closed year keeps the partners its split was booked for, archived
// since or not: its split is done, so it has no problem.
func TestSplit_of_a_closed_year_keeps_its_partners(t *testing.T) {
	w := newWorld(t)
	w.twoPartners()
	w.years.pl = []periods.AccountBalance{{AccountID: "sales", BalanceMinor: -10_000}}
	w.store.splits = map[string]owners.Split{"y25": {YearID: "y25", Shares: []owners.Share{
		{PartnerID: "a", ShareBasisPoints: 6000}, {PartnerID: "b", ShareBasisPoints: 4000}}}}
	closed := date("2026-01-05")
	w.years.years[0].ClosedAt = &closed
	archived := date("2026-02-01")
	w.store.partners[1].ArchivedAt = &archived

	got, err := w.svc.Split(ctx(), "y25")
	require.NoError(t, err)
	assert.NoError(t, got.Problem)
	require.Len(t, got.Partners, 2)
	assert.Equal(t, "b", got.Partners[1].ID)
	assert.Equal(t, int64(4_000), got.Allocations[1].TotalMinor)

	// An open year leaves the archived partner out: their share is a problem.
	w.years.years[0].ClosedAt = nil
	got, err = w.svc.Split(ctx(), "y25")
	require.NoError(t, err)
	assert.ErrorIs(t, got.Problem, owners.ErrSplitPartners)
	assert.Len(t, got.Partners, 1)
}

// --- closing ---

func TestClosingLines_moves_the_result_and_the_private_accounts_to_capital(t *testing.T) {
	w := newWorld(t)
	w.twoPartners()
	w.store.splits = map[string]owners.Split{"y25": {YearID: "y25", Shares: []owners.Share{
		{PartnerID: "a", ShareBasisPoints: 6000}, {PartnerID: "b", ShareBasisPoints: 4000}}}}
	w.bal.on["2025-12-31"] = []journal.Balance{{AccountID: "wd-a", DebitMinor: 700}}

	lines, err := w.svc.ClosingLines(ctx(), y2025, "result", 10_000)
	require.NoError(t, err)
	assert.Equal(t, []journal.Line{
		{AccountID: "result", AmountMinor: 10_000, Description: "Profit split"},
		{AccountID: "cap-a", AmountMinor: -6_000, Description: "Profit share Anna"},
		{AccountID: "wd-a", AmountMinor: -700, Description: "Private withdrawals Anna to capital"},
		{AccountID: "cap-a", AmountMinor: 700, Description: "Private withdrawals Anna to capital"},
		{AccountID: "cap-b", AmountMinor: -4_000, Description: "Profit share Bo"},
	}, lines)
}

func TestClosingLines_nothing_for_a_BV_and_the_problem_without_a_split(t *testing.T) {
	w := newWorld(t)
	w.store.form = owners.BV
	lines, err := w.svc.ClosingLines(ctx(), y2025, "result", 10_000)
	require.NoError(t, err)
	assert.Nil(t, lines)

	w.store.form = owners.VOF
	w.twoPartners()
	_, err = w.svc.ClosingLines(ctx(), y2025, "result", 10_000)
	assert.ErrorIs(t, err, owners.ErrSplitMissing)
}
