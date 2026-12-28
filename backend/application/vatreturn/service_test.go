package vatreturn_test

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	app "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/domain/periods"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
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

func ctx() context.Context {
	c := tenant.WithTenantID(context.Background(), tenantID)
	c = tenant.WithUserID(c, "user-1")
	return tenant.WithRole(c, tenant.RoleCustomerOwner)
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

// store keeps periods and returns fixed journal rows per period start.
type store struct {
	periods     []vatreturn.Period
	rows        map[time.Time][]vatreturn.Row
	corrRows    []vatreturn.Row
	corrIDs     []string
	corrections map[string][]string
	icp         []vatreturn.ICPRow

	// changed are the filed periods ChangedSinceFiled reports, by id.
	changed map[string]bool

	rowsCalls          int
	rowsPerPeriodCalls int
	fileAllCalls       int
	correctionCalls    int
	changedCalls       int

	registered bool
	sales      map[int]int64
	ossRows    []vatreturn.OSSRow
	ossFiled   []vatreturn.OSSFiling
}

func (s *store) Periods(context.Context) ([]vatreturn.Period, error) { return s.periods, nil }
func (s *store) Rows(_ context.Context, from, _ time.Time) ([]vatreturn.Row, error) {
	s.rowsCalls++
	return s.rows[from], nil
}
func (s *store) CorrectionRows(_ context.Context, p vatreturn.Period) ([]vatreturn.Row, []string, error) {
	s.correctionCalls++
	if p.Filed == nil {
		return nil, nil, nil
	}
	return s.corrRows, s.corrIDs, nil
}
func (s *store) ChangedSinceFiled(_ context.Context, ps []vatreturn.Period) (map[string]bool, error) {
	s.changedCalls++
	out := map[string]bool{}
	for _, p := range ps {
		if p.Filed == nil {
			panic("ChangedSinceFiled of a period not filed: " + p.ID)
		}
		if s.changed[p.ID] {
			out[p.ID] = true
		}
	}
	return out, nil
}
func (s *store) Lines(context.Context, vatreturn.Period, vatreturn.LineQuery) (vatreturn.LinePage, error) {
	return vatreturn.LinePage{Lines: []vatreturn.Line{{EntryID: "e1"}}, Total: 1}, nil
}
func (s *store) ICPRows(context.Context, time.Time, time.Time) ([]vatreturn.ICPRow, error) {
	return s.icp, nil
}
func (s *store) File(_ context.Context, id string, f vatreturn.Filing) error {
	for i := range s.periods {
		if s.periods[i].ID == id {
			f := f
			s.periods[i].Filed = &f
		}
	}
	return nil
}
func (s *store) RowsPerPeriod(_ context.Context, ps []vatreturn.Period) (map[string][]vatreturn.Row, error) {
	s.rowsPerPeriodCalls++
	out := map[string][]vatreturn.Row{}
	for _, p := range ps {
		out[p.ID] = s.rows[p.Start]
	}
	return out, nil
}
func (s *store) FileAll(_ context.Context, fs map[string]vatreturn.Filing) error {
	s.fileAllCalls++
	for i := range s.periods {
		if f, ok := fs[s.periods[i].ID]; ok {
			if s.periods[i].Filed != nil {
				return vatreturn.ErrAlreadyFiled
			}
			f := f
			s.periods[i].Filed = &f
		}
	}
	return nil
}
func (s *store) AddCorrection(_ context.Context, id string, f vatreturn.Filing, ids []string) (string, error) {
	if s.corrections == nil {
		s.corrections = map[string][]string{}
	}
	s.corrections[id] = ids
	s.corrIDs, s.corrRows = nil, nil
	return "c1", nil
}
func (s *store) OSSRows(context.Context, time.Time, time.Time) ([]vatreturn.OSSRow, error) {
	return s.ossRows, nil
}
func (s *store) DistanceSales(_ context.Context, _ string, _ []string, from, _ time.Time) (int64, error) {
	return s.sales[from.Year()], nil
}
func (s *store) OSSFilings(context.Context) ([]vatreturn.OSSFiling, error) { return s.ossFiled, nil }
func (s *store) FileOSS(_ context.Context, f vatreturn.OSSFiling) error {
	s.ossFiled = append(s.ossFiled, f)
	return nil
}
func (s *store) OSSRegistered(context.Context) (bool, error)       { return s.registered, nil }
func (s *store) SetOSSRegistered(_ context.Context, on bool) error { s.registered = on; return nil }

type codes struct{ list []vat.Code }

func (c *codes) List(context.Context) ([]vat.Code, error) { return c.list, nil }
func (c *codes) CreateAll(_ context.Context, cs []vat.Code) error {
	c.list = append(c.list, cs...)
	return nil
}
func (c *codes) SetRate(_ context.Context, id string, rate int) (vat.Code, error) {
	for i := range c.list {
		if c.list[i].ID == id {
			c.list[i].RateBasisPoints = rate
			return c.list[i], nil
		}
	}
	return vat.Code{}, vat.ErrCodeNotFound
}

type profile struct{ country string }

func (p profile) Get(context.Context) (*settingsDomain.CompanyProfile, error) {
	return &settingsDomain.CompanyProfile{Address: settingsDomain.CompanyAddress{Country: p.country}}, nil
}
func (profile) Upsert(context.Context, *settingsDomain.CompanyProfile) error { return nil }

type layout struct{ calls int }

func (l *layout) LayOut(context.Context) error { l.calls++; return nil }

var sales1a = []vatreturn.Row{
	{Boxes: []string{"1a"}, Kind: vat.Sales, Side: vatreturn.Base, AmountMinor: -100000},
	{Boxes: []string{"1a"}, Kind: vat.Sales, Side: vatreturn.Payable, AmountMinor: -21000},
	{Boxes: []string{"5b"}, Kind: vat.Purchase, Side: vatreturn.Input, AmountMinor: 4250},
}

func setUp(t *testing.T, today string) (*app.Service, *store, *codes, *eventrecordtest.Outbox) {
	st := &store{
		periods: []vatreturn.Period{
			{ID: "q1", Start: d("2026-01-01"), End: d("2026-03-31")},
			{ID: "q2", Start: d("2026-04-01"), End: d("2026-06-30")},
		},
		rows:  map[time.Time][]vatreturn.Row{d("2026-01-01"): sales1a},
		sales: map[int]int64{},
	}
	cs := &codes{list: vat.SeedFor("NL", "en")[:3]}
	out := &eventrecordtest.Outbox{}
	now := d(today).Add(9 * time.Hour)
	svc := app.NewService(app.Deps{DB: mockDB(t), Store: st, OSS: st, Layout: &layout{}, Codes: cs, Profile: profile{"NL"}, Outbox: out,
		Now: func() time.Time { return now }})
	return svc, st, cs, out
}

func TestReturns_newest_first_with_status(t *testing.T) {
	svc, _, _, _ := setUp(t, "2026-05-10")
	list, err := svc.Returns(ctx())
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "q2", list[0].Period.ID)
	assert.Equal(t, app.Open, list[0].Status)
	assert.Equal(t, app.Due, list[1].Status)
	assert.Equal(t, int64(1000), list[1].Boxes[vatreturn.Box1a].Turnover)
	assert.Equal(t, int64(210-43), list[1].Boxes.Payable(), "5b rounds up")
}

// The list reads the filed boxes as kept and asks once which filed
// periods changed since; the open periods' boxes come in one read. No
// correction is worked out: that is for the period's page.
func TestReturns_list_reads_no_corrections(t *testing.T) {
	svc, st, _, _ := setUp(t, "2026-07-10")
	filed := vatreturn.Whole{vatreturn.Box1a: {Turnover: 900, VAT: 189}}
	st.periods[0].Filed = &vatreturn.Filing{Boxes: filed}
	st.periods = append([]vatreturn.Period{{ID: "q4", Start: d("2025-10-01"), End: d("2025-12-31"), Filed: &vatreturn.Filing{Boxes: vatreturn.Whole{}}}},
		st.periods...)
	st.changed = map[string]bool{"q1": true}
	st.corrIDs = []string{"e7"}

	list, err := svc.Returns(ctx())
	require.NoError(t, err)
	require.Len(t, list, 3)
	assert.Equal(t, 0, st.correctionCalls, "no correction worked out for the list")
	assert.Equal(t, 0, st.rowsCalls, "no read per period")
	assert.Equal(t, 1, st.changedCalls, "one question for every filed period")
	assert.Equal(t, 1, st.rowsPerPeriodCalls, "the open periods' boxes in one read")
	q2, q1, q4 := list[0], list[1], list[2]
	assert.Equal(t, app.Due, q2.Status)
	assert.False(t, q2.Changed)
	assert.Equal(t, filed, q1.Boxes, "as filed")
	assert.True(t, q1.Changed)
	assert.Nil(t, q1.Correction)
	assert.False(t, q4.Changed)
}

// A period's page works out its correction, and only its.
func TestReturn_works_out_the_correction(t *testing.T) {
	svc, st, _, _ := setUp(t, "2026-07-10")
	st.periods[0].Filed = &vatreturn.Filing{Boxes: vatreturn.Whole{}}
	st.corrIDs = []string{"e7"}
	r, err := svc.Return(ctx(), "q1")
	require.NoError(t, err)
	assert.Equal(t, 1, st.correctionCalls)
	require.NotNil(t, r.Correction)
	assert.True(t, r.Changed)

	st.corrIDs = nil
	r, err = svc.Return(ctx(), "q1")
	require.NoError(t, err)
	assert.Nil(t, r.Correction)
	assert.False(t, r.Changed)
}

func TestFile_keeps_the_boxes_locks_and_records(t *testing.T) {
	svc, st, _, out := setUp(t, "2026-05-10")
	_, err := svc.File(ctx(), "q2")
	assert.ErrorIs(t, err, vatreturn.ErrPeriodNotOver)

	got, err := svc.File(ctx(), "q1")
	require.NoError(t, err)
	assert.Equal(t, app.Filed, got.Status)
	require.NotNil(t, st.periods[0].Filed)
	assert.Equal(t, "user-1", st.periods[0].Filed.FiledBy)
	assert.Equal(t, int64(210), st.periods[0].Filed.Boxes[vatreturn.Box1a].VAT)
	require.Len(t, out.Events, 1)
	assert.Equal(t, float64(167), out.Events[0].Payload["data"].(map[string]any)["payable_euros"])

	_, err = svc.File(ctx(), "q1")
	assert.ErrorIs(t, err, vatreturn.ErrAlreadyFiled)
}

func TestFileElsewhere_marks_every_earlier_period_in_one_pass(t *testing.T) {
	svc, st, _, out := setUp(t, "2026-07-10")
	st.periods = append([]vatreturn.Period{{ID: "q4", Start: d("2025-10-01"), End: d("2025-12-31")}}, st.periods...)
	st.periods = append(st.periods, vatreturn.Period{ID: "q3", Start: d("2026-07-01"), End: d("2026-09-30")})

	list, err := svc.FileElsewhere(ctx(), "q1")
	require.NoError(t, err)
	assert.Equal(t, 2, st.rowsPerPeriodCalls, "the boxes of every period marked in one read, and of the list's open ones in another")
	assert.Equal(t, 1, st.fileAllCalls, "every period marked in one write")
	assert.Equal(t, 0, st.correctionCalls, "no correction worked out while marking")
	for _, id := range []string{"q4", "q1"} {
		p, _ := find(st.periods, id)
		require.NotNil(t, p.Filed, id)
		assert.True(t, p.Filed.Elsewhere, id)
		assert.Equal(t, "user-1", p.Filed.FiledBy)
	}
	q1, _ := find(st.periods, "q1")
	assert.Equal(t, int64(210), q1.Filed.Boxes[vatreturn.Box1a].VAT, "the journal's boxes are kept")
	q2, _ := find(st.periods, "q2")
	assert.Nil(t, q2.Filed, "later periods stay open")

	require.Len(t, list, 4)
	assert.Equal(t, app.Filed, list[2].Status)
	assert.True(t, list[2].Period.Filed.Elsewhere)

	require.Len(t, out.Events, 2, "one event per marked period")
	for i, want := range []string{"2025-10-01", "2026-01-01"} {
		e := out.Events[i]
		assert.Equal(t, "bookkeeping.vat_return.filed_elsewhere", e.Subject)
		data := e.Payload["data"].(map[string]any)
		assert.Equal(t, want, data["start_date"], "oldest first")
		assert.NotContains(t, data, "payable_euros", "no amounts")
	}

	_, err = svc.FileElsewhere(ctx(), "q1")
	assert.ErrorIs(t, err, vatreturn.ErrAlreadyFiled)
	_, err = svc.FileElsewhere(ctx(), "q3")
	assert.ErrorIs(t, err, vatreturn.ErrPeriodNotOver)
}

// Marking four years of returns at once reads and writes a fixed number
// of times and works out no correction inside the write.
func TestFileElsewhere_sixteen_periods_work_out_no_corrections(t *testing.T) {
	svc, st, _, out := setUp(t, "2026-12-11")
	st.periods = nil
	for s := d("2022-10-01"); !s.After(d("2026-10-01")); s = s.AddDate(0, 3, 0) {
		st.periods = append(st.periods, vatreturn.Period{ID: s.Format(time.DateOnly), Start: s, End: s.AddDate(0, 3, -1)})
	}
	st.corrIDs = []string{"e7"}
	list, err := svc.FileElsewhere(ctx(), "2026-07-01")
	require.NoError(t, err)
	require.Len(t, list, 17)
	assert.Len(t, out.Events, 16)
	assert.Equal(t, 0, st.correctionCalls)
	assert.Equal(t, 0, st.rowsCalls)
	assert.Equal(t, 1, st.changedCalls)
	assert.Equal(t, 1, st.fileAllCalls)
	assert.Equal(t, app.Open, list[0].Status)
	for _, s := range list[1:] {
		assert.Equal(t, app.Filed, s.Status)
	}
}

func TestFileElsewhere_owner_only(t *testing.T) {
	svc, st, _, out := setUp(t, "2026-07-10")
	_, err := svc.FileElsewhere(tenant.WithRole(ctx(), tenant.RoleCustomerAdmin), "q1")
	assert.ErrorIs(t, err, app.ErrOwnerOnly)
	assert.Nil(t, st.periods[0].Filed)
	assert.Empty(t, out.Events)
}

func find(ps []vatreturn.Period, id string) (vatreturn.Period, bool) {
	for _, p := range ps {
		if p.ID == id {
			return p, true
		}
	}
	return vatreturn.Period{}, false
}

func TestCorrection_shows_and_files_with_its_entries(t *testing.T) {
	svc, st, _, out := setUp(t, "2026-07-10")
	_, err := svc.File(ctx(), "q1")
	require.NoError(t, err)
	_, err = svc.FileCorrection(ctx(), "q2")
	assert.ErrorIs(t, err, vatreturn.ErrNotFiled)
	_, err = svc.FileCorrection(ctx(), "q1")
	assert.ErrorIs(t, err, vatreturn.ErrNothingToCorrect)

	st.corrRows = []vatreturn.Row{
		{Boxes: []string{"1a"}, Kind: vat.Sales, Side: vatreturn.Base, AmountMinor: -1000000},
		{Boxes: []string{"1a"}, Kind: vat.Sales, Side: vatreturn.Payable, AmountMinor: -210000},
	}
	st.corrIDs = []string{"e7", "e8"}
	r, err := svc.Return(ctx(), "q1")
	require.NoError(t, err)
	require.NotNil(t, r.Correction)
	assert.Equal(t, 2, r.Correction.Entries)
	assert.True(t, r.Correction.NeedsSuppletie, "EUR 2,100 is above the EUR 1,000 threshold")
	assert.Equal(t, int64(210), r.Boxes[vatreturn.Box1a].VAT, "the filed boxes stay as filed")

	got, err := svc.FileCorrection(ctx(), "q1")
	require.NoError(t, err)
	assert.Nil(t, got.Correction)
	assert.Equal(t, []string{"e7", "e8"}, st.corrections["q1"])
	assert.Equal(t, "bookkeeping.vat_correction.filed", out.Events[len(out.Events)-1].Subject)
}

func TestICP(t *testing.T) {
	svc, st, _, _ := setUp(t, "2026-05-10")
	st.icp = []vatreturn.ICPRow{{Country: "DE", VATNumber: "DE123456789", AmountMinor: 50000, EntryID: "e1"},
		{Country: "BE", AmountMinor: 100, EntryID: "e2"}}
	l, err := svc.ICP(ctx(), "q1")
	require.NoError(t, err)
	require.Len(t, l.Lines, 1)
	assert.Equal(t, int64(500), l.Lines[0].Goods)
	require.Len(t, l.Missing, 1)
	_, err = svc.ICP(ctx(), "nope")
	assert.ErrorIs(t, err, vatreturn.ErrPeriodNotFound)
}

// checks are VIES answers kept per VAT number.
type checks map[string]lookups.VATCheck

func (c checks) SaveCheck(context.Context, *lookups.VATCheck) error { return nil }
func (c checks) GetCheck(_ context.Context, n string) (*lookups.VATCheck, error) {
	v, ok := c[n]
	if !ok {
		return nil, lookups.ErrVATCheckNotFound
	}
	return &v, nil
}
func (c checks) Checks(_ context.Context, ns []string) (map[string]lookups.VATCheck, error) {
	out := map[string]lookups.VATCheck{}
	for _, n := range ns {
		if v, ok := c[n]; ok {
			out[n] = v
		}
	}
	return out, nil
}

func TestICP_ShowsEachCustomersVIESCheck(t *testing.T) {
	svc, st, _, _ := setUp(t, "2026-05-10")
	checked := time.Date(2026, 4, 2, 9, 0, 0, 0, time.UTC)
	svc = svc.WithVATChecks(checks{"DE123456789": {VATNumber: "DE123456789", Valid: true, CheckedAt: checked}})
	st.icp = []vatreturn.ICPRow{
		{Country: "DE", VATNumber: "DE 123456789", AmountMinor: 50000, EntryID: "e1"},
		{Country: "BE", VATNumber: "BE0123456789", AmountMinor: 20000, EntryID: "e2"},
	}
	l, err := svc.ICP(ctx(), "q1")
	require.NoError(t, err)
	require.Len(t, l.Lines, 2)
	require.Contains(t, l.Checks, "DE123456789")
	assert.True(t, l.Checks["DE123456789"].Valid)
	assert.NotContains(t, l.Checks, "BE0123456789", "never checked")
}

func TestOSS_overview_adds_codes_and_tracks_the_threshold(t *testing.T) {
	svc, st, cs, _ := setUp(t, "2026-05-10")
	st.sales[2026] = 850_000
	ov, err := svc.OSS(ctx())
	require.NoError(t, err)
	assert.Equal(t, "NL", ov.Home)
	assert.NotEmpty(t, ov.Rates)
	assert.Greater(t, len(cs.list), 3, "OSS codes added")
	assert.Equal(t, vatreturn.ThresholdNear, ov.ThisYear.Status)
	assert.False(t, ov.Active)
	require.Len(t, ov.Quarters, 8)
	assert.Equal(t, d("2026-04-01"), ov.Quarters[0].Start)
	assert.False(t, ov.Quarters[0].Over)

	st.sales[2025] = 1_200_000
	_, active, err := svc.OSSFor(ctx())
	require.NoError(t, err)
	assert.True(t, active, "passed last year")
}

func TestOSS_registration_and_filing(t *testing.T) {
	svc, st, _, out := setUp(t, "2026-05-10")
	ov, err := svc.SetOSSRegistered(ctx(), true)
	require.NoError(t, err)
	assert.True(t, ov.Registered)
	assert.True(t, ov.Active)
	home, active, err := svc.OSSFor(ctx())
	require.NoError(t, err)
	assert.Equal(t, "NL", home)
	assert.True(t, active)

	st.ossRows = []vatreturn.OSSRow{{Country: "DE", RateBasisPoints: 1900, Side: vatreturn.Base, AmountMinor: -10000},
		{Country: "DE", RateBasisPoints: 1900, Side: vatreturn.Payable, AmountMinor: -1900}}
	_, err = svc.FileOSS(ctx(), d("2026-04-01"))
	assert.ErrorIs(t, err, vatreturn.ErrOSSNotOver)
	_, err = svc.FileOSS(ctx(), d("2026-02-01"))
	assert.ErrorIs(t, err, vatreturn.ErrInvalidQuarter)
	q, err := svc.FileOSS(ctx(), d("2026-01-01"))
	require.NoError(t, err)
	require.Len(t, q.Lines, 1)
	assert.Equal(t, int64(1900), q.Lines[0].VATMinor)
	assert.Equal(t, "bookkeeping.oss_return.filed", out.Events[len(out.Events)-1].Subject)

	_, err = svc.SetOSSRate(ctx(), "x", 20000)
	assert.ErrorIs(t, err, vat.ErrInvalidRate)
}

// reopened answers the reopened invoices (drafts keeping their number)
// dated in a range.
type reopened map[string]time.Time

func (r reopened) KeptNumbersBetween(_ context.Context, from, to time.Time) ([]string, error) {
	var out []string
	for n, at := range r {
		if !at.Before(from) && !at.After(to) {
			out = append(out, n)
		}
	}
	return out, nil
}

func withReopened(t *testing.T, today string, r reopened) (*app.Service, *store) {
	_, st, cs, out := setUp(t, today)
	now := d(today).Add(9 * time.Hour)
	svc := app.NewService(app.Deps{DB: mockDB(t), Store: st, OSS: st, Layout: &layout{}, Codes: cs, Profile: profile{"NL"}, Outbox: out,
		Reopened: r, Now: func() time.Time { return now }})
	return svc, st
}

func TestFile_refused_while_a_reopened_invoice_is_dated_in_the_period(t *testing.T) {
	r := reopened{"2026-0007": d("2026-02-14")}
	svc, st := withReopened(t, "2026-05-10", r)

	got, err := svc.Return(ctx(), "q1")
	require.NoError(t, err)
	assert.ErrorIs(t, got.CanFile, periods.ErrHasReopenedInvoice, "the return says so")
	_, err = svc.File(ctx(), "q1")
	assert.ErrorIs(t, err, periods.ErrHasReopenedInvoice)
	assert.Contains(t, err.Error(), "2026-0007")
	assert.Nil(t, st.periods[0].Filed)
	_, err = svc.FileElsewhere(ctx(), "q1")
	assert.ErrorIs(t, err, periods.ErrHasReopenedInvoice)

	delete(r, "2026-0007")
	_, err = svc.File(ctx(), "q1")
	assert.NoError(t, err, "issued again: the return is filed")
}
