package assets_test

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appassets "github.com/adirkuhn/commerceos/application/assets"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ledger"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

var now = time.Date(2026, 5, 6, 9, 0, 0, 0, time.UTC)

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 50; i++ {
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
	byID   map[string]*assets.Asset
	posted map[time.Time]string
	n      int
}

func (s *store) Create(_ context.Context, a *assets.Asset) error {
	s.n++
	a.ID = "asset-" + string(rune('0'+s.n))
	c := *a
	s.byID[a.ID] = &c
	return nil
}
func (s *store) Update(_ context.Context, a *assets.Asset) error {
	c := *a
	s.byID[a.ID] = &c
	return nil
}
func (s *store) Delete(_ context.Context, id string) error { delete(s.byID, id); return nil }
func (s *store) Get(_ context.Context, id string) (*assets.Asset, error) {
	if a, ok := s.byID[id]; ok {
		c := *a
		return &c, nil
	}
	return nil, assets.ErrNotFound
}
func (s *store) List(context.Context, assets.Filter) ([]assets.Asset, error) {
	var out []assets.Asset
	for _, a := range s.byID {
		out = append(out, *a)
	}
	return out, nil
}
func (s *store) ByLine(_ context.Context, line assets.FromLine) (*assets.Asset, error) {
	for _, a := range s.byID {
		if a.From != nil && *a.From == line {
			return a, nil
		}
	}
	return nil, nil
}
func (s *store) PostedMonths(context.Context, string) (map[time.Time]string, error) {
	return s.posted, nil
}

type chart struct {
	accounts []ledger.Account
	setup    *ledger.Setup
	assigned map[ledger.Role]string
}

func (c *chart) List(context.Context) ([]ledger.Account, error) { return c.accounts, nil }
func (c *chart) CreateAll(_ context.Context, as []ledger.Account) error {
	for i, a := range as {
		a.ID = "new-" + string(a.Role)
		as[i] = a
		c.accounts = append(c.accounts, a)
	}
	return nil
}
func (c *chart) AssignRoles(_ context.Context, roles map[ledger.Role]string) error {
	c.assigned = roles
	for i, a := range c.accounts {
		for r, id := range roles {
			if a.ID == id {
				c.accounts[i].Role = r
			}
		}
	}
	return nil
}
func (c *chart) Get(context.Context) (*ledger.Setup, error) { return c.setup, nil }
func (c *chart) Save(context.Context, ledger.Setup) error   { return nil }

type shop struct{}

func (shop) Get(context.Context) (*settingsDomain.TenantSettings, error) {
	return &settingsDomain.TenantSettings{DefaultCurrency: "EUR", Language: "en"}, nil
}
func (shop) Upsert(context.Context, *settingsDomain.TenantSettings) error { return nil }

type docs map[string]*incoming.Document

func (d docs) Get(_ context.Context, id string) (*incoming.Document, error) {
	if x, ok := d[id]; ok {
		return x, nil
	}
	return nil, incoming.ErrNotFound
}

type fixture struct {
	svc    *appassets.Service
	store  *store
	chart  *chart
	docs   docs
	outbox *eventrecordtest.Outbox
}

func setUp(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{store: &store{byID: map[string]*assets.Asset{}}, docs: docs{}, outbox: &eventrecordtest.Outbox{},
		chart: &chart{setup: &ledger.Setup{TenantID: tenantID}, accounts: []ledger.Account{
			{ID: "cost", Code: "0200", Type: ledger.FixedAssets, Role: ledger.RoleFixedAssets},
			{ID: "dep", Code: "0210", Type: ledger.FixedAssets, Role: ledger.RoleAccumulatedDepreciation},
			{ID: "exp", Code: "4800", Type: ledger.Expenses, Role: ledger.RoleDepreciation},
			{ID: "bank", Code: "1100", Type: ledger.LiquidAssets, Role: ledger.RoleBank},
			{ID: "other-exp", Code: "4900", Type: ledger.Expenses},
		}}}
	f.svc = appassets.NewService(appassets.Deps{DB: mockDB(t), Store: f.store, Chart: f.chart, Roles: f.chart, Setups: f.chart,
		Settings: shop{}, Documents: f.docs, Outbox: f.outbox, Now: func() time.Time { return now }})
	return f
}

func till() appassets.Input {
	return appassets.Input{Name: "Till", PurchaseDate: date(2026, 1, 10), Cost: 120000, LifeMonths: 12}
}

func TestCreate_TakesTheRoleAccountsAndStartsTheMonthItWasBought(t *testing.T) {
	f := setUp(t)

	a, err := f.svc.Create(shopCtx(), till())

	require.NoError(t, err)
	assert.Equal(t, "cost", a.AssetAccountID)
	assert.Equal(t, "dep", a.DepreciationAccountID)
	assert.Equal(t, "exp", a.ExpenseAccountID)
	assert.Equal(t, date(2026, 1, 1), a.StartMonth)
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.fixed_asset.created", e.Subject)
	assert.NotContains(t, e.Data(), "name", "the asset is not named in events")
}

func TestCreate_ProratedFirstMonthStaysThroughAnEdit(t *testing.T) {
	f := setUp(t)
	in := till()
	yes := true
	in.ProrateFirstMonth = &yes
	a, err := f.svc.Create(shopCtx(), in)
	require.NoError(t, err)
	assert.True(t, a.ProrateFirstMonth)

	in.ProrateFirstMonth = nil
	in.Name = "Till 2"
	got, err := f.svc.Update(shopCtx(), a.ID, in)
	require.NoError(t, err)
	assert.True(t, got.ProrateFirstMonth, "an edit that does not say keeps it")

	no := false
	in.ProrateFirstMonth = &no
	got, err = f.svc.Update(shopCtx(), a.ID, in)
	require.NoError(t, err)
	assert.False(t, got.ProrateFirstMonth)
}

func TestCreate_Refusals(t *testing.T) {
	f := setUp(t)
	in := till()
	in.ExpenseAccountID = "nope"
	_, err := f.svc.Create(shopCtx(), in)
	assert.ErrorIs(t, err, assets.ErrAccountUnknown)

	f.chart.setup = nil
	_, err = f.svc.Create(shopCtx(), till())
	assert.ErrorIs(t, err, ledger.ErrNotSetUp)
}

func TestCreate_FromABookedPurchaseLineOnce(t *testing.T) {
	f := setUp(t)
	f.docs["draft"] = &incoming.Document{ID: "draft", Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Lines: []incoming.Line{{Position: 0}}}
	f.docs["booked"] = &incoming.Document{ID: "booked", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, Lines: []incoming.Line{{Position: 0}}}
	in := till()

	in.From = &assets.FromLine{DocumentID: "draft"}
	_, err := f.svc.Create(shopCtx(), in)
	assert.ErrorIs(t, err, assets.ErrLineNotUsable)

	f.docs["credit"] = &incoming.Document{ID: "credit", Kind: incoming.CreditNote, Status: incoming.Booked, Lines: []incoming.Line{{Position: 0}}}
	in.From = &assets.FromLine{DocumentID: "credit"}
	_, err = f.svc.Create(shopCtx(), in)
	assert.ErrorIs(t, err, assets.ErrLineNotUsable, "a credit note's line is no purchase")

	in.From = &assets.FromLine{DocumentID: "booked", Position: 3}
	_, err = f.svc.Create(shopCtx(), in)
	assert.ErrorIs(t, err, assets.ErrLineNotUsable, "no such line")

	in.From = &assets.FromLine{DocumentID: "booked"}
	a, err := f.svc.Create(shopCtx(), in)
	require.NoError(t, err)
	assert.Equal(t, "booked", a.From.DocumentID)
	_, err = f.svc.Create(shopCtx(), in)
	assert.ErrorIs(t, err, assets.ErrLineAlreadyAsset)

	in.From = nil
	_, err = f.svc.Update(shopCtx(), a.ID, in)
	assert.ErrorIs(t, err, assets.ErrFromLineImmutable)
}

func TestDisposeAndRestore(t *testing.T) {
	f := setUp(t)
	a, err := f.svc.Create(shopCtx(), till())
	require.NoError(t, err)

	_, err = f.svc.Dispose(shopCtx(), a.ID, appassets.DisposeInput{On: date(2026, 3, 31), Proceeds: 100000, ProceedsAccountID: strp("nope")})
	assert.ErrorIs(t, err, assets.ErrAccountUnknown)

	d, err := f.svc.Dispose(shopCtx(), a.ID, appassets.DisposeInput{On: date(2026, 3, 31), Proceeds: 100000, ProceedsAccountID: strp("bank")})
	require.NoError(t, err)
	assert.Equal(t, date(2026, 3, 31), *d.DisposedOn)
	ev := f.outbox.Events[len(f.outbox.Events)-1]
	assert.Equal(t, "bookkeeping.fixed_asset.disposed", ev.Subject)
	assert.EqualValues(t, 10000, ev.Data()["result_minor"], "1,200 - 300 written off = 900 book value; sold for 1,000")

	_, err = f.svc.Update(shopCtx(), a.ID, till())
	assert.ErrorIs(t, err, assets.ErrDisposed)

	r, err := f.svc.UndoDisposal(shopCtx(), a.ID)
	require.NoError(t, err)
	assert.Nil(t, r.DisposedOn)
	assert.Equal(t, "bookkeeping.fixed_asset.restored", f.outbox.Events[len(f.outbox.Events)-1].Subject)
}

func TestGet_ScheduleWithWhatIsPosted(t *testing.T) {
	f := setUp(t)
	a, err := f.svc.Create(shopCtx(), till())
	require.NoError(t, err)
	f.store.posted = map[time.Time]string{date(2026, 1, 1): "entry-jan"}

	d, err := f.svc.Get(shopCtx(), a.ID)

	require.NoError(t, err)
	require.Len(t, d.Schedule, 12)
	assert.Equal(t, "entry-jan", d.Schedule[0].EntryID)
	assert.True(t, d.Schedule[3].Written, "April is over on 6 May")
	assert.False(t, d.Schedule[4].Written)
	assert.Equal(t, int64(40000), d.Accumulated)
	assert.Equal(t, int64(80000), d.BookValue)
	assert.Equal(t, int64(120000), d.Schedule[11].After)
}

func TestSetUpAccounts_AddsWhatTheChartLacks(t *testing.T) {
	f := setUp(t)

	acc, err := f.svc.SetUpAccounts(shopCtx(), map[ledger.Role]string{ledger.RoleDisposalResult: "other-exp"})

	require.NoError(t, err)
	assert.True(t, acc.Complete())
	assert.Equal(t, "other-exp", acc.Roles[ledger.RoleDisposalResult].ID)
	assert.Equal(t, "bookkeeping.fixed_asset_accounts.set_up", f.outbox.Events[0].Subject)
}

func TestRegister(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Create(shopCtx(), till())
	require.NoError(t, err)

	r, err := f.svc.Register(shopCtx(), date(2026, 1, 1), date(2026, 12, 31))

	require.NoError(t, err)
	require.Len(t, r.Rows, 1)
	assert.Equal(t, int64(120000), r.Totals.Depreciation)
}

func strp(s string) *string { return &s }
