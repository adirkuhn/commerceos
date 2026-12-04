package journal_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

var (
	now = time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)
	day = time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
)

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 20; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// memStore keeps entries in memory.
type memStore struct {
	entries   []journal.Entry
	locks     int
	seq       int
	yearStart *time.Time
}

func (m *memStore) Insert(_ context.Context, e *journal.Entry) error {
	m.seq++
	e.ID = fmt.Sprintf("e%d", m.seq)
	for i := range e.Lines {
		e.Lines[i].ID = fmt.Sprintf("%s-l%d", e.ID, i)
	}
	m.entries = append(m.entries, *e)
	return nil
}

func (m *memStore) reversedBy(id string) string {
	for _, e := range m.entries {
		if e.ReversesID == id {
			return e.ID
		}
	}
	return ""
}

func (m *memStore) Get(_ context.Context, id string) (*journal.Entry, error) {
	for _, e := range m.entries {
		if e.ID == id {
			e.ReversedByID = m.reversedBy(id)
			return &e, nil
		}
	}
	return nil, journal.ErrNotFound
}

func (m *memStore) FindBySource(_ context.Context, src journal.Source) (*journal.Entry, error) {
	for _, e := range m.entries {
		if e.Source != nil && *e.Source == src {
			return &e, nil
		}
	}
	return nil, nil
}

func (m *memStore) LatestBySource(context.Context, string, string) (*journal.Entry, error) {
	return nil, nil
}

func (m *memStore) CurrentOpening(context.Context) (*journal.Entry, error) {
	for _, e := range m.entries {
		if e.Kind == journal.KindOpening && m.reversedBy(e.ID) == "" {
			return &e, nil
		}
	}
	return nil, nil
}

func (m *memStore) LockOpening(context.Context) error { m.locks++; return nil }

func (m *memStore) List(context.Context, journal.Filter) ([]journal.Entry, int, error) {
	return m.entries, len(m.entries), nil
}

func (m *memStore) AccountLines(_ context.Context, q journal.AccountQuery) (journal.AccountLedger, error) {
	m.yearStart = q.YearStart
	return journal.AccountLedger{Total: len(q.AccountID)}, nil
}

func (m *memStore) TrialBalance(_ context.Context, _, _, yearStart *time.Time) ([]journal.Balance, error) {
	m.yearStart = yearStart
	return []journal.Balance{{AccountID: "bank"}}, nil
}

// books is the shop's lock and years.
type books struct {
	lock  periods.Lock
	years []periods.Year
}

func (b *books) Lock(context.Context) (periods.Lock, error)    { return b.lock, nil }
func (b *books) Years(context.Context) ([]periods.Year, error) { return b.years, nil }

type accounts []ledger.Account

func (a accounts) List(context.Context) ([]ledger.Account, error) { return a, nil }

var chart = accounts{{ID: "bank", Code: "1100"}, {ID: "sales", Code: "8000"}, {ID: "vat", Code: "1600"}}

func setup(t *testing.T, acc accounts) (*journalapp.Service, *memStore, *eventrecordtest.Outbox) {
	svc, store, out, _ := setupBooks(t, acc)
	return svc, store, out
}

func setupBooks(t *testing.T, acc accounts) (*journalapp.Service, *memStore, *eventrecordtest.Outbox, *books) {
	store := &memStore{}
	out := &eventrecordtest.Outbox{}
	b := &books{}
	poster := journalapp.NewPoster(store, acc, b, out).WithClock(func() time.Time { return now })
	return journalapp.NewService(mockDB(t), poster, store, store, b), store, out, b
}

func ptr(t time.Time) *time.Time { return &t }

func TestPoster_refusesLockedDates(t *testing.T) {
	svc, store, out, b := setupBooks(t, chart)
	e, err := svc.CreateManual(shopCtx(), day, "", sale())
	require.NoError(t, err)
	b.lock = periods.Lock{VATTo: ptr(day)}

	_, err = svc.CreateManual(shopCtx(), day, "", sale())
	assert.ErrorIs(t, err, periods.ErrLocked)
	_, err = svc.ReverseManual(shopCtx(), e.ID, day)
	assert.ErrorIs(t, err, periods.ErrLocked)
	assert.Len(t, store.entries, 1)
	assert.Len(t, out.Events, 1)

	r, err := svc.ReverseManual(shopCtx(), e.ID, day.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Equal(t, day.AddDate(0, 0, 1), r.Date)
}

func TestPoster_closingEntriesAreLockedByClosedYearsOnly(t *testing.T) {
	store := &memStore{}
	b := &books{lock: periods.Lock{YearsTo: ptr(day.AddDate(-1, 0, 0)), VATTo: ptr(day.AddDate(0, 1, 0))}}
	poster := journalapp.NewPoster(store, chart, b, &eventrecordtest.Outbox{}).WithClock(func() time.Time { return now })
	c, err := poster.Post(shopCtx(), journal.Draft{Kind: journal.KindClosing, Date: day, Lines: sale()})
	require.NoError(t, err)
	_, err = poster.Reverse(shopCtx(), c.ID, day)
	require.NoError(t, err)
	_, err = poster.Post(shopCtx(), journal.Draft{Kind: journal.KindManual, Date: day, Lines: sale()})
	assert.ErrorIs(t, err, periods.ErrLocked)
	_, err = poster.Post(shopCtx(), journal.Draft{Kind: journal.KindClosing, Date: day.AddDate(-1, 0, 0), Lines: sale()})
	assert.ErrorIs(t, err, periods.ErrLocked)
}

func TestSetOpening_respectsTheLock(t *testing.T) {
	svc, store, _, b := setupBooks(t, chart)
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := svc.SetOpening(shopCtx(), jan, sale())
	require.NoError(t, err)
	b.lock = periods.Lock{VATTo: ptr(time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC))}

	_, err = svc.SetOpening(shopCtx(), jan, sale())
	assert.ErrorIs(t, err, periods.ErrLocked)
	assert.Len(t, store.entries, 1, "a locked opening date leaves the books as they were")

	_, err = svc.SetOpening(shopCtx(), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), sale())
	require.NoError(t, err)
	require.Len(t, store.entries, 3)
	assert.Equal(t, time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), store.entries[1].Date, "the old one is reversed on the first open day")
}

func TestTrialBalance_passesTheStartOfFromsYear(t *testing.T) {
	svc, store, _, b := setupBooks(t, chart)
	b.years = []periods.Year{
		{ID: "y25", Start: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)},
		{ID: "y26", Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)},
	}
	_, err := svc.TrialBalance(shopCtx(), ptr(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)), nil)
	require.NoError(t, err)
	require.NotNil(t, store.yearStart)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), *store.yearStart)

	_, err = svc.TrialBalance(shopCtx(), ptr(time.Date(2020, 3, 1, 0, 0, 0, 0, time.UTC)), nil)
	require.NoError(t, err)
	assert.Nil(t, store.yearStart)
}

func TestAccountLines_profitAndLossAccountsStartTheYearAtZero(t *testing.T) {
	typed := accounts{{ID: "bank", Code: "1100", Type: ledger.LiquidAssets}, {ID: "sales", Code: "8000", Type: ledger.Revenue}}
	svc, store, _, b := setupBooks(t, typed)
	b.years = []periods.Year{{ID: "y26", Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}}
	from := ptr(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))

	_, err := svc.AccountLines(shopCtx(), journal.AccountQuery{AccountID: "sales", From: from})
	require.NoError(t, err)
	require.NotNil(t, store.yearStart)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), *store.yearStart)

	_, err = svc.AccountLines(shopCtx(), journal.AccountQuery{AccountID: "bank", From: from})
	require.NoError(t, err)
	assert.Nil(t, store.yearStart, "a balance sheet account carries everything before")

	_, err = svc.AccountLines(shopCtx(), journal.AccountQuery{AccountID: "sales"})
	require.NoError(t, err)
	assert.Nil(t, store.yearStart, "without from every line is listed")
}

func sale() []journal.Line {
	return []journal.Line{{AccountID: "bank", AmountMinor: 12100}, {AccountID: "sales", AmountMinor: -10000}, {AccountID: "vat", AmountMinor: -2100}}
}

func TestCreateManual_postsAndRecords(t *testing.T) {
	svc, store, out := setup(t, chart)
	e, err := svc.CreateManual(shopCtx(), day, "Cash sale", sale())
	require.NoError(t, err)
	assert.Equal(t, "e1", e.ID)
	assert.Equal(t, journal.KindManual, e.Kind)
	assert.Equal(t, tenantID, e.TenantID)
	require.Len(t, store.entries, 1)

	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.journal_entry.posted", ev.Subject)
	data := ev.Payload["data"].(map[string]any)
	assert.Equal(t, "manual", data["kind"])
	assert.Equal(t, "2026-03-31", data["entry_date"])
	assert.EqualValues(t, 3, data["lines"])
	assert.EqualValues(t, 12100, data["total_minor_units"])
	assert.NotContains(t, data, "description")
}

func TestCreateManual_rejects(t *testing.T) {
	t.Run("account not in the chart", func(t *testing.T) {
		svc, store, out := setup(t, chart)
		_, err := svc.CreateManual(shopCtx(), day, "", []journal.Line{{AccountID: "bank", AmountMinor: 1}, {AccountID: "elsewhere", AmountMinor: -1}})
		assert.ErrorIs(t, err, journal.ErrUnknownAccount)
		assert.Empty(t, store.entries)
		assert.Empty(t, out.Events)
	})
	t.Run("no chart", func(t *testing.T) {
		svc, _, _ := setup(t, nil)
		_, err := svc.CreateManual(shopCtx(), day, "", sale())
		assert.ErrorIs(t, err, ledger.ErrNotSetUp)
	})
	t.Run("unbalanced", func(t *testing.T) {
		svc, _, _ := setup(t, chart)
		_, err := svc.CreateManual(shopCtx(), day, "", []journal.Line{{AccountID: "bank", AmountMinor: 2}, {AccountID: "sales", AmountMinor: -1}})
		assert.ErrorIs(t, err, journal.ErrUnbalanced)
	})
}

func TestPoster_isIdempotentPerSource(t *testing.T) {
	store := &memStore{}
	out := &eventrecordtest.Outbox{}
	poster := journalapp.NewPoster(store, chart, &books{}, out).WithClock(func() time.Time { return now })
	src := &journal.Source{Type: "sales_invoice", ID: "inv-1", Version: 1}
	first, err := poster.Post(shopCtx(), journal.Draft{Kind: journal.KindAuto, Date: day, Source: src, Lines: sale()})
	require.NoError(t, err)
	again, err := poster.Post(shopCtx(), journal.Draft{Kind: journal.KindAuto, Date: day, Source: src, Lines: sale()})
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	assert.Len(t, store.entries, 1)
	require.Len(t, out.Events, 1)
	assert.Equal(t, "sales_invoice", out.Events[0].Payload["data"].(map[string]any)["source_type"])
}

func TestReverseManual(t *testing.T) {
	svc, store, out := setup(t, chart)
	e, err := svc.CreateManual(shopCtx(), day, "", sale())
	require.NoError(t, err)

	r, err := svc.ReverseManual(shopCtx(), e.ID, day.AddDate(0, 0, 3))
	require.NoError(t, err)
	assert.Equal(t, journal.KindReversal, r.Kind)
	assert.Equal(t, e.ID, r.ReversesID)
	assert.Equal(t, int64(-12100), r.Lines[0].AmountMinor)
	require.Len(t, store.entries, 2)
	assert.Equal(t, []string{"bookkeeping.journal_entry.posted", "bookkeeping.journal_entry.reversed"}, out.Subjects())
	data := out.Events[1].Payload["data"].(map[string]any)
	assert.Equal(t, r.ID, data["reversal_id"])
	assert.Equal(t, "2026-04-03", data["entry_date"])
	assert.Equal(t, e.ID, out.Events[1].Payload["entity_id"])

	_, err = svc.ReverseManual(shopCtx(), e.ID, day.AddDate(0, 0, 3))
	assert.ErrorIs(t, err, journal.ErrAlreadyReversed)
	_, err = svc.ReverseManual(shopCtx(), "missing", day)
	assert.ErrorIs(t, err, journal.ErrNotFound)
}

func TestReverseManual_onlyHandMadeEntries(t *testing.T) {
	svc, store, _ := setup(t, chart)
	store.entries = []journal.Entry{
		{ID: "auto", Kind: journal.KindAuto, Date: day, Source: &journal.Source{Type: "sales_invoice", ID: "i", Version: 1}, Lines: sale()},
		{ID: "open", Kind: journal.KindOpening, Date: day, Lines: sale()},
	}
	for _, id := range []string{"auto", "open"} {
		_, err := svc.ReverseManual(shopCtx(), id, day)
		assert.ErrorIs(t, err, journal.ErrNotReversible, id)
	}
}

func TestSetOpening(t *testing.T) {
	svc, store, out := setup(t, chart)
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	none, err := svc.Opening(shopCtx())
	require.NoError(t, err)
	assert.Nil(t, none)

	first, err := svc.SetOpening(shopCtx(), jan, sale())
	require.NoError(t, err)
	assert.Equal(t, journal.KindOpening, first.Kind)
	assert.Equal(t, 1, store.locks)

	second, err := svc.SetOpening(shopCtx(), jan, []journal.Line{{AccountID: "bank", AmountMinor: 500}, {AccountID: "sales", AmountMinor: -500}})
	require.NoError(t, err)
	require.Len(t, store.entries, 3, "first, its reversal, second")
	assert.Equal(t, first.ID, store.entries[1].ReversesID)
	assert.Equal(t, jan, store.entries[1].Date)

	cur, err := svc.Opening(shopCtx())
	require.NoError(t, err)
	assert.Equal(t, second.ID, cur.ID)

	cleared, err := svc.SetOpening(shopCtx(), jan, nil)
	require.NoError(t, err)
	assert.Nil(t, cleared)
	cur, err = svc.Opening(shopCtx())
	require.NoError(t, err)
	assert.Nil(t, cur)
	assert.Equal(t, []string{
		"bookkeeping.journal_entry.posted",
		"bookkeeping.journal_entry.reversed", "bookkeeping.journal_entry.posted",
		"bookkeeping.journal_entry.reversed",
	}, out.Subjects())

	nothing, err := svc.SetOpening(shopCtx(), jan, nil)
	require.NoError(t, err)
	assert.Nil(t, nothing)
	assert.Len(t, out.Events, 4, "clearing nothing raises nothing")
}

func TestSetOpening_newDateBeforeOldReversesOnOldDate(t *testing.T) {
	svc, store, _ := setup(t, chart)
	feb := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := svc.SetOpening(shopCtx(), feb, sale())
	require.NoError(t, err)
	_, err = svc.SetOpening(shopCtx(), jan, sale())
	require.NoError(t, err)
	assert.Equal(t, feb, store.entries[1].Date)
	assert.Equal(t, jan, store.entries[2].Date)
}

func TestReads(t *testing.T) {
	svc, _, _ := setup(t, chart)
	_, err := svc.CreateManual(shopCtx(), day, "", sale())
	require.NoError(t, err)

	list, total, err := svc.List(shopCtx(), journal.Filter{})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Len(t, list, 1)

	got, err := svc.Get(shopCtx(), list[0].ID)
	require.NoError(t, err)
	assert.Equal(t, list[0].ID, got.ID)

	ledg, err := svc.AccountLines(shopCtx(), journal.AccountQuery{AccountID: "bank"})
	require.NoError(t, err)
	assert.Equal(t, 4, ledg.Total)
	_, err = svc.AccountLines(shopCtx(), journal.AccountQuery{AccountID: "elsewhere"})
	assert.ErrorIs(t, err, journal.ErrUnknownAccount)

	tb, err := svc.TrialBalance(shopCtx(), nil, nil)
	require.NoError(t, err)
	assert.Len(t, tb, 1)
}
