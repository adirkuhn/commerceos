package periods_test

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
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func d(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func dp(s string) *time.Time { t := d(s); return &t }

func ctxAs(role tenant.Role) context.Context {
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	ctx = tenant.WithUserID(ctx, "user-1")
	return tenant.WithRole(ctx, role)
}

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

// store keeps years, VAT periods and the journal in memory.
type store struct {
	years   []periods.Year
	vat     []periods.VATPeriod
	freq    periods.Frequency
	month   int
	first   *time.Time
	last    *time.Time
	pl      []periods.AccountBalance
	entries []journal.Entry
	seq     int

	// Who State was asked as: still a super admin (RLS bypassed), and
	// for which shop.
	stateAsAdmin bool
	stateTenant  string

	// The start of the books (periodsapp.BooksStart).
	books   *time.Time
	state   periods.BooksStartState
	removed []time.Time
	locked  int
}

func (s *store) BooksFrom(context.Context) (*time.Time, error) { return s.books, nil }
func (s *store) LockPosting(context.Context) error             { s.locked++; return nil }
func (s *store) State(ctx context.Context, _ *time.Time, _ *time.Time) (periods.BooksStartState, error) {
	s.stateAsAdmin, s.stateTenant = tenant.IsSuperAdmin(ctx), tenant.IDFromContext(ctx)
	return s.state, nil
}
func (s *store) SetBooksFrom(_ context.Context, from *time.Time) error {
	s.books = from
	if from != nil {
		s.first = from
	}
	return nil
}
func (s *store) RemoveBefore(_ context.Context, from time.Time) error {
	s.removed = append(s.removed, from)
	var years []periods.Year
	for _, y := range s.years {
		if !y.End.Before(from) {
			years = append(years, y)
		}
	}
	s.years = years
	var vat []periods.VATPeriod
	for _, p := range s.vat {
		if !p.End.Before(from) {
			vat = append(vat, p)
		}
	}
	s.vat = vat
	return nil
}

func (s *store) id(prefix string) string { s.seq++; return fmt.Sprintf("%s%d", prefix, s.seq) }

func (s *store) Years(context.Context) ([]periods.Year, error) {
	return append([]periods.Year(nil), s.years...), nil
}
func (s *store) VATPeriods(context.Context) ([]periods.VATPeriod, error) {
	return append([]periods.VATPeriod(nil), s.vat...), nil
}
func (s *store) AddYears(_ context.Context, ys []periods.Year) error {
	for _, y := range ys {
		y.ID = s.id("y")
		s.years = append(s.years, y)
	}
	return nil
}
func (s *store) DropYears(_ context.Context, ids []string) error {
	var keep []periods.Year
	for _, y := range s.years {
		if !contains(ids, y.ID) {
			keep = append(keep, y)
		}
	}
	s.years = keep
	return nil
}
func (s *store) AddVATPeriods(_ context.Context, ps []periods.VATPeriod) error {
	for _, p := range ps {
		p.ID = s.id("v")
		s.vat = append(s.vat, p)
	}
	return nil
}
func (s *store) DropVATPeriods(_ context.Context, ids []string) error {
	var keep []periods.VATPeriod
	for _, p := range s.vat {
		if !contains(ids, p.ID) {
			keep = append(keep, p)
		}
	}
	s.vat = keep
	return nil
}
func (s *store) SetClosed(_ context.Context, id string, at *time.Time, by string) error {
	for i := range s.years {
		if s.years[i].ID == id {
			s.years[i].ClosedAt, s.years[i].ClosedBy = at, by
		}
	}
	return nil
}
func (s *store) Frequency(context.Context) (periods.Frequency, error) {
	if s.freq == "" {
		return periods.DefaultFrequency, nil
	}
	return s.freq, nil
}
func (s *store) SetFrequency(_ context.Context, f periods.Frequency) error { s.freq = f; return nil }
func (s *store) StartMonth(context.Context) (int, error) {
	if s.month == 0 {
		return periods.DefaultStartMonth, nil
	}
	return s.month, nil
}
func (s *store) SetStartMonth(_ context.Context, m int) error { s.month = m; return nil }
func (s *store) FirstDay(context.Context) (*time.Time, error)              { return s.first, nil }
func (s *store) LastEntryDay(context.Context) (*time.Time, error)          { return s.last, nil }
func (s *store) Lock(context.Context) (periods.Lock, error) {
	return periods.LockOf(s.years, s.vat), nil
}
func (s *store) LockYears(context.Context) error { return nil }
func (s *store) ProfitAndLoss(context.Context, time.Time, time.Time) ([]periods.AccountBalance, error) {
	return s.pl, nil
}

func (s *store) Post(_ context.Context, dr journal.Draft) (*journal.Entry, error) {
	e, err := journal.NewEntry(tenantID, dr, time.Now())
	if err != nil {
		return nil, err
	}
	if err := periods.LockOf(s.years, s.vat).Check(e.Date, e.Kind == journal.KindClosing); err != nil {
		return nil, err
	}
	e.ID = s.id("e")
	s.entries = append(s.entries, *e)
	return e, nil
}

func (s *store) Reverse(_ context.Context, id string, date time.Time) (*journal.Entry, error) {
	for i, e := range s.entries {
		if e.ID == id {
			r, err := e.Reverse(date, time.Now())
			if err != nil {
				return nil, err
			}
			r.ID = s.id("e")
			s.entries[i].ReversedByID = r.ID
			s.entries = append(s.entries, *r)
			return r, nil
		}
	}
	return nil, journal.ErrNotFound
}

func (s *store) List(_ context.Context, f journal.Filter) ([]journal.Entry, int, error) {
	var out []journal.Entry
	for _, e := range s.entries {
		if (f.Kind == "" || e.Kind == f.Kind) && (f.From == nil || !e.Date.Before(*f.From)) && (f.To == nil || !e.Date.After(*f.To)) {
			out = append(out, e)
		}
	}
	return out, len(out), nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type chart []ledger.Account

func (c chart) List(context.Context) ([]ledger.Account, error) { return c, nil }

var accounts = chart{{ID: "res", Code: "0500", Role: ledger.RoleResult}, {ID: "rev", Code: "8000", Type: ledger.Revenue},
	{ID: "exp", Code: "4000", Type: ledger.Expenses}}

func setUp(t *testing.T, today string) (*periodsapp.Service, *store, *eventrecordtest.Outbox) {
	st := &store{first: dp("2025-03-01")}
	out := &eventrecordtest.Outbox{}
	now := d(today).Add(10 * time.Hour)
	svc := periodsapp.NewService(periodsapp.Deps{DB: mockDB(t), Store: st, Books: st, Poster: st, Entries: st, Chart: accounts, Outbox: out,
		Now: func() time.Time { return now }})
	return svc, st, out
}

func spans[T interface{ Range() (time.Time, time.Time) }](list []T) []string {
	out := make([]string, len(list))
	for i, x := range list {
		s, e := x.Range()
		out[i] = s.Format(time.DateOnly) + ".." + e.Format(time.DateOnly)
	}
	return out
}

func TestOverview_laysOutYearsAndQuartersThroughToday(t *testing.T) {
	svc, _, _ := setUp(t, "2026-05-10")
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerUser))
	require.NoError(t, err)
	assert.Equal(t, []string{"2025-03-01..2025-12-31", "2026-01-01..2026-12-31"}, spans(ov.Years))
	assert.Equal(t, periods.Quarterly, ov.Frequency)
	assert.Len(t, ov.VAT, 6)
	assert.Equal(t, "2025-03-01..2025-03-31", spans(ov.VAT)[0])
	assert.Equal(t, "2026-04-01..2026-06-30", spans(ov.VAT)[5])
	assert.Nil(t, ov.Lock.Date())

	again, err := svc.Overview(ctxAs(tenant.RoleCustomerUser))
	require.NoError(t, err)
	assert.Equal(t, spans(ov.Years), spans(again.Years), "laying out again changes nothing")
}

func TestOverview_withoutChartIsEmpty(t *testing.T) {
	svc, st, _ := setUp(t, "2026-05-10")
	st.first = nil
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerUser))
	require.NoError(t, err)
	assert.Empty(t, ov.Years)
	assert.Empty(t, ov.VAT)
}

func TestSetFrequency(t *testing.T) {
	svc, st, out := setUp(t, "2026-02-10")
	_, err := svc.SetFrequency(ctxAs(tenant.RoleCustomerAdmin), "weekly")
	assert.ErrorIs(t, err, periods.ErrInvalidFreq)

	ov, err := svc.SetFrequency(ctxAs(tenant.RoleCustomerAdmin), periods.Monthly)
	require.NoError(t, err)
	assert.Equal(t, periods.Monthly, ov.Frequency)
	assert.Len(t, ov.VAT, 12, "March 2025 through February 2026")
	assert.Equal(t, periods.Monthly, st.freq)
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.vat_frequency.changed", ev.Subject)
	assert.Equal(t, "month", ev.Payload["data"].(map[string]any)["frequency"])

	_, err = svc.SetFrequency(ctxAs(tenant.RoleCustomerAdmin), periods.Monthly)
	require.NoError(t, err)
	assert.Len(t, out.Events, 1, "no change, no event")
}

func TestSetStartMonth_laysOutTheOpenYearsAgain(t *testing.T) {
	svc, st, out := setUp(t, "2026-05-10")
	_, err := svc.SetStartMonth(ctxAs(tenant.RoleCustomerAdmin), 13)
	assert.ErrorIs(t, err, periods.ErrStartMonthInvalid)

	ov, err := svc.SetStartMonth(ctxAs(tenant.RoleCustomerAdmin), 7)
	require.NoError(t, err)
	assert.Equal(t, 7, ov.StartMonth)
	assert.Equal(t, 7, st.month)
	assert.Equal(t, []string{"2025-03-01..2025-06-30", "2025-07-01..2026-06-30"}, spans(ov.Years))
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.fiscal_year_start.changed", ev.Subject)
	data := ev.Payload["data"].(map[string]any)
	assert.EqualValues(t, 7, data["start_month"])
	assert.EqualValues(t, 1, data["previous"])

	_, err = svc.SetStartMonth(ctxAs(tenant.RoleCustomerAdmin), 7)
	require.NoError(t, err)
	assert.Len(t, out.Events, 1, "no change, no event")
}

func TestSetStartMonth_refusedInsideAFiledVATPeriod(t *testing.T) {
	svc, st, _ := setUp(t, "2026-05-10")
	_, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)
	filed := d("2026-04-20")
	for i := range st.vat {
		if st.vat[i].Start.Equal(d("2026-01-01")) {
			st.vat[i].FiledAt = &filed
		}
	}
	_, err = svc.SetStartMonth(ctxAs(tenant.RoleCustomerAdmin), 2)
	assert.ErrorIs(t, err, periods.ErrStartSplitsVAT)
	assert.Equal(t, 0, st.month, "nothing saved")
}

func TestClose_movesTheResultAndLocksTheYear(t *testing.T) {
	svc, st, out := setUp(t, "2026-05-10")
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)
	y25, y26 := ov.Years[0].ID, ov.Years[1].ID
	st.pl = []periods.AccountBalance{{AccountID: "rev", BalanceMinor: -50000}, {AccountID: "exp", BalanceMinor: 20000}}

	p, err := svc.ClosingPreview(ctxAs(tenant.RoleCustomerAdmin), y25)
	require.NoError(t, err)
	assert.NoError(t, p.Blocked)
	assert.Equal(t, int64(30000), p.ResultMinor)
	assert.Equal(t, "res", p.ResultAccount.ID)

	p26, err := svc.ClosingPreview(ctxAs(tenant.RoleCustomerAdmin), y26)
	require.NoError(t, err)
	assert.ErrorIs(t, p26.Blocked, periods.ErrYearNotOver)
	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), y26)
	assert.ErrorIs(t, err, periods.ErrYearNotOver)

	y, err := svc.Close(ctxAs(tenant.RoleCustomerAdmin), y25)
	require.NoError(t, err)
	require.NotNil(t, y.ClosedAt)
	assert.Equal(t, "user-1", y.ClosedBy)
	require.Len(t, st.entries, 1)
	c := st.entries[0]
	assert.Equal(t, journal.KindClosing, c.Kind)
	assert.Equal(t, d("2025-12-31"), c.Date)
	assert.Equal(t, int64(-30000), c.Lines[2].AmountMinor, "profit credited to the result account")

	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.financial_year.closed", ev.Subject)
	assert.EqualValues(t, 30000, ev.Payload["data"].(map[string]any)["result_minor_units"])

	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), y25)
	assert.ErrorIs(t, err, periods.ErrYearClosed)
	lock, err := svc.Lock(ctxAs(tenant.RoleCustomerUser))
	require.NoError(t, err)
	assert.Equal(t, dp("2025-12-31"), lock.Date())
}

func TestClose_withoutMovementPostsNothing(t *testing.T) {
	svc, st, _ := setUp(t, "2026-05-10")
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)
	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), ov.Years[0].ID)
	require.NoError(t, err)
	assert.Empty(t, st.entries)
}

func TestClose_whileALaterVATPeriodIsFiled(t *testing.T) {
	svc, st, _ := setUp(t, "2026-05-10")
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)
	filed := d("2026-04-20")
	for i := range st.vat {
		if st.vat[i].End.Equal(d("2026-03-31")) {
			st.vat[i].FiledAt = &filed
		}
	}
	st.pl = []periods.AccountBalance{{AccountID: "rev", BalanceMinor: -100}}
	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), ov.Years[0].ID)
	require.NoError(t, err, "the closing entry books no VAT, so a filed VAT period after the year does not stop it")
}

func TestReopen(t *testing.T) {
	svc, st, out := setUp(t, "2026-05-10")
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerOwner))
	require.NoError(t, err)
	y25 := ov.Years[0].ID
	st.pl = []periods.AccountBalance{{AccountID: "rev", BalanceMinor: -50000}}
	_, err = svc.Close(ctxAs(tenant.RoleCustomerOwner), y25)
	require.NoError(t, err)

	_, err = svc.Reopen(ctxAs(tenant.RoleCustomerAdmin), y25)
	assert.ErrorIs(t, err, periodsapp.ErrOwnerOnly)

	y, err := svc.Reopen(ctxAs(tenant.RoleCustomerOwner), y25)
	require.NoError(t, err)
	assert.Nil(t, y.ClosedAt)
	require.Len(t, st.entries, 2)
	assert.Equal(t, journal.KindReversal, st.entries[1].Kind)
	assert.Equal(t, d("2025-12-31"), st.entries[1].Date)
	assert.Equal(t, []string{"bookkeeping.financial_year.closed", "bookkeeping.financial_year.reopened"}, out.Subjects())

	_, err = svc.Reopen(ctxAs(tenant.RoleCustomerOwner), y25)
	assert.ErrorIs(t, err, periods.ErrYearOpen)
}

func TestReopen_blockedByAFiledVATPeriodInTheYear(t *testing.T) {
	svc, st, _ := setUp(t, "2026-05-10")
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerOwner))
	require.NoError(t, err)
	_, err = svc.Close(ctxAs(tenant.RoleCustomerOwner), ov.Years[0].ID)
	require.NoError(t, err)
	filed := d("2026-01-20")
	st.vat[3].FiledAt = &filed // October to December 2025
	_, err = svc.Reopen(ctxAs(tenant.RoleCustomerOwner), ov.Years[0].ID)
	assert.ErrorIs(t, err, periods.ErrVATFiledInYear)
}

// reopenedAt answers which reopened invoices (drafts keeping their
// number) are dated in a range, and remembers the range asked for.
type reopenedAt struct {
	on     map[string]time.Time
	from   time.Time
	to     time.Time
	called int
}

func (r *reopenedAt) KeptNumbersBetween(_ context.Context, from, to time.Time) ([]string, error) {
	r.called++
	r.from, r.to = from, to
	var out []string
	for n, at := range r.on {
		if !at.Before(from) && !at.After(to) {
			out = append(out, n)
		}
	}
	return out, nil
}

func TestClose_refusedWhileAReopenedInvoiceIsDatedInTheYear(t *testing.T) {
	st := &store{first: dp("2025-03-01")}
	now := d("2026-05-10").Add(10 * time.Hour)
	reopened := &reopenedAt{on: map[string]time.Time{"2025-0042": d("2025-11-03")}}
	svc := periodsapp.NewService(periodsapp.Deps{DB: mockDB(t), Store: st, Books: st, Poster: st, Entries: st, Chart: accounts,
		Outbox: &eventrecordtest.Outbox{}, Reopened: reopened, Now: func() time.Time { return now }})
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)
	y25 := ov.Years[0].ID

	p, err := svc.ClosingPreview(ctxAs(tenant.RoleCustomerAdmin), y25)
	require.NoError(t, err)
	assert.ErrorIs(t, p.Blocked, periods.ErrHasReopenedInvoice, "the preview says so")
	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), y25)
	assert.ErrorIs(t, err, periods.ErrHasReopenedInvoice)
	assert.Contains(t, err.Error(), "2025-0042")
	assert.Equal(t, d("2025-12-31"), reopened.to, "asked for the year's days")
	assert.Empty(t, st.entries, "nothing posted")

	delete(reopened.on, "2025-0042")
	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), y25)
	assert.NoError(t, err, "issued again: the year closes")
}
