package stockbooks_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/stockbooks"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	domain "github.com/adirkuhn/commerceos/domain/stockbooks"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "00000000-0000-0000-0000-0000000000aa"

func ctx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 30; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type store struct {
	from     *time.Time
	assigned map[ledger.Role]string
	rows     []domain.Row
	asOf     time.Time
	balance  int64
}

func (s *store) From(context.Context) (*time.Time, error)       { return s.from, nil }
func (s *store) SetFrom(_ context.Context, f *time.Time) error { s.from = f; return nil }
func (s *store) AssignRoles(_ context.Context, r map[ledger.Role]string) error {
	s.assigned = r
	return nil
}
func (s *store) OnHand(_ context.Context, asOf time.Time) ([]domain.Row, error) {
	s.asOf = asOf
	return s.rows, nil
}
func (s *store) Balance(context.Context, string, time.Time) (int64, error) { return s.balance, nil }

type chart struct{ accounts []ledger.Account }

func (c *chart) List(context.Context) ([]ledger.Account, error) { return c.accounts, nil }
func (c *chart) CreateAll(_ context.Context, as []ledger.Account) error {
	for i, a := range as {
		a.ID = fmt.Sprintf("new-%d", i)
		c.accounts = append(c.accounts, a)
	}
	return nil
}

type setups struct{ setup *ledger.Setup }

func (s setups) Get(context.Context) (*ledger.Setup, error) { return s.setup, nil }
func (s setups) Save(context.Context, ledger.Setup) error    { return nil }

type settings struct{}

func (settings) Get(context.Context) (*settingsDomain.TenantSettings, error) {
	return &settingsDomain.TenantSettings{Language: "en"}, nil
}
func (settings) Upsert(context.Context, *settingsDomain.TenantSettings) error { return nil }

type poster struct {
	lock   periods.Lock
	posted []journal.Draft
}

func (p *poster) Post(_ context.Context, d journal.Draft) (*journal.Entry, error) {
	p.posted = append(p.posted, d)
	return &journal.Entry{ID: "entry-1"}, nil
}
func (p *poster) Lock(context.Context) (periods.Lock, error) { return p.lock, nil }

type outbox struct{ subjects []string }

func (o *outbox) Enqueue(_ context.Context, subject, _ string, payload []byte, _ time.Time) error {
	var m map[string]any
	_ = json.Unmarshal(payload, &m)
	o.subjects = append(o.subjects, subject)
	return nil
}

type fixture struct {
	svc    *stockbooks.Service
	store  *store
	chart  *chart
	poster *poster
	outbox *outbox
}

func newFixture(t *testing.T, setup *ledger.Setup) fixture {
	f := fixture{store: &store{}, chart: &chart{accounts: []ledger.Account{
		{ID: "eq", Code: "0500", Name: "Equity"},
		{ID: "cogs", Code: "7000", Name: "Cost", Taxonomy: "WKprInhInh"},
	}}, poster: &poster{}, outbox: &outbox{}}
	f.svc = stockbooks.NewService(stockbooks.Deps{DB: mockDB(t), Store: f.store, Chart: f.chart, Setups: setups{setup},
		Settings: settings{}, Poster: f.poster, Outbox: f.outbox})
	return f
}

var start = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)

func TestEnable_addsTheStockAccountsAndAsksForPosting(t *testing.T) {
	f := newFixture(t, &ledger.Setup{Scheme: "nl-rgs-3.8"})
	got, err := f.svc.Enable(ctx(), start.Add(15*time.Hour), nil)
	require.NoError(t, err)
	require.NotNil(t, got.From)
	assert.Equal(t, start, *got.From)
	assert.Equal(t, map[ledger.Role]string{ledger.RoleCostOfSales: "cogs"}, f.store.assigned, "an RGS account with the role's code is reused")
	assert.Len(t, f.chart.accounts, 6, "four accounts are added")
	assert.Contains(t, f.outbox.subjects, "bookkeeping.stock_books.changed")
	assert.Contains(t, f.outbox.subjects, "bookkeeping.posting.catch_up_requested")
}

func TestEnable_needsAChartAndAnOpenStart(t *testing.T) {
	f := newFixture(t, nil)
	_, err := f.svc.Enable(ctx(), start, nil)
	assert.ErrorIs(t, err, ledger.ErrNotSetUp)

	f = newFixture(t, &ledger.Setup{})
	lockedTo := start
	f.poster.lock = periods.Lock{YearsTo: &lockedTo}
	_, err = f.svc.Enable(ctx(), start, nil)
	assert.ErrorIs(t, err, domain.ErrFromLocked)
	assert.Nil(t, f.store.from)
}

func TestDisable_stopsAndAsksForPosting(t *testing.T) {
	f := newFixture(t, &ledger.Setup{})
	f.store.from = &start
	got, err := f.svc.Disable(ctx())
	require.NoError(t, err)
	assert.Nil(t, got.From)
	assert.Contains(t, f.outbox.subjects, "bookkeeping.posting.catch_up_requested")
}

func cost(n int64) *int64 { return &n }

func TestPostOpening_postsStockOnHandTheDayBeforeTheStart(t *testing.T) {
	f := newFixture(t, &ledger.Setup{})
	f.chart.accounts = append(f.chart.accounts, ledger.Account{ID: "stock", Role: ledger.RoleStock})
	f.store.from = &start
	f.store.rows = []domain.Row{{SKUID: "a", Quantity: 3, UnitCost: cost(400)}, {SKUID: "b", Quantity: 2}}

	_, err := f.svc.PostOpening(ctx(), "stock")
	assert.ErrorIs(t, err, domain.ErrOpeningCounterAccount)

	e, err := f.svc.PostOpening(ctx(), "eq")
	require.NoError(t, err)
	assert.Equal(t, "entry-1", e.ID)
	assert.Equal(t, start.AddDate(0, 0, -1), f.store.asOf)
	require.Len(t, f.poster.posted, 1)
	d := f.poster.posted[0]
	assert.Equal(t, journal.KindManual, d.Kind)
	assert.Equal(t, start, d.Date)
	assert.Equal(t, "Opening stock", d.Description)
	assert.Equal(t, []journal.Line{{AccountID: "stock", AmountMinor: 1200}, {AccountID: "eq", AmountMinor: -1200}}, d.Lines)
	assert.Contains(t, f.outbox.subjects, "bookkeeping.stock_opening.posted")
}

func TestPostOpening_needsStockBooksAndStock(t *testing.T) {
	f := newFixture(t, &ledger.Setup{})
	_, err := f.svc.PostOpening(ctx(), "eq")
	assert.ErrorIs(t, err, domain.ErrNotOn)

	f.store.from = &start
	f.store.rows = []domain.Row{{SKUID: "b", Quantity: 2}}
	_, err = f.svc.PostOpening(ctx(), "eq")
	assert.ErrorIs(t, err, domain.ErrOpeningNothing)
}

func TestValuation_comparesWithTheStockAccountWhenOn(t *testing.T) {
	f := newFixture(t, &ledger.Setup{})
	f.store.rows = []domain.Row{{SKUID: "a", Quantity: 3, UnitCost: cost(400)}}
	v, err := f.svc.Valuation(ctx(), start)
	require.NoError(t, err)
	assert.Nil(t, v.Booked, "off: nothing booked to compare with")

	f.chart.accounts = append(f.chart.accounts, ledger.Account{ID: "stock", Role: ledger.RoleStock})
	f.store.from = &start
	f.store.balance = 1000
	v, err = f.svc.Valuation(ctx(), start)
	require.NoError(t, err)
	require.NotNil(t, v.Difference())
	assert.Equal(t, int64(200), *v.Difference())
}
