package periods_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/periods"
)

func d(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func dp(s string) *time.Time {
	t := d(s)
	return &t
}

func ranges[T interface{ Range() (time.Time, time.Time) }](list []T) []string {
	out := make([]string, len(list))
	for i, x := range list {
		s, e := x.Range()
		out[i] = s.Format(time.DateOnly) + ".." + e.Format(time.DateOnly)
	}
	return out
}

func TestLock_date_is_the_later_of_closed_years_and_filed_vat_periods(t *testing.T) {
	assert.Nil(t, periods.Lock{}.Date())
	assert.Equal(t, dp("2025-12-31"), periods.Lock{YearsTo: dp("2025-12-31")}.Date())
	assert.Equal(t, dp("2026-03-31"), periods.Lock{YearsTo: dp("2025-12-31"), VATTo: dp("2026-03-31")}.Date())
	assert.Equal(t, dp("2025-12-31"), periods.Lock{YearsTo: dp("2025-12-31"), VATTo: dp("2025-09-30")}.Date())
}

func TestLock_check_refuses_dates_on_or_before_the_lock(t *testing.T) {
	l := periods.Lock{YearsTo: dp("2025-12-31"), VATTo: dp("2026-03-31")}
	assert.ErrorIs(t, l.Check(d("2026-03-31"), false), periods.ErrLocked)
	assert.ErrorIs(t, l.Check(d("2025-06-01"), false), periods.ErrLocked)
	assert.NoError(t, l.Check(d("2026-04-01"), false))
	assert.NoError(t, periods.Lock{}.Check(d("2000-01-01"), false))
}

func TestLock_check_for_year_closing_ignores_filed_vat_periods(t *testing.T) {
	l := periods.Lock{YearsTo: dp("2024-12-31"), VATTo: dp("2026-03-31")}
	assert.NoError(t, l.Check(d("2025-12-31"), true))
	assert.ErrorIs(t, l.Check(d("2024-12-31"), true), periods.ErrLocked)
}

func TestLock_open_moves_a_locked_date_to_the_first_open_day(t *testing.T) {
	l := periods.Lock{VATTo: dp("2026-03-31")}
	assert.Equal(t, d("2026-04-01"), l.Open(d("2026-02-10")))
	assert.Equal(t, d("2026-04-01"), l.Open(d("2026-03-31")))
	assert.Equal(t, d("2026-05-05"), l.Open(d("2026-05-05")))
	assert.Equal(t, d("2020-01-01"), periods.Lock{}.Open(d("2020-01-01")))
	assert.Equal(t, dp("2026-04-01"), l.FirstOpen())
	assert.Nil(t, periods.Lock{}.FirstOpen())
}

func TestLock_from_years_and_vat_periods(t *testing.T) {
	now := d("2026-04-10")
	years := []periods.Year{
		{Start: d("2024-03-01"), End: d("2024-12-31"), ClosedAt: &now},
		{Start: d("2025-01-01"), End: d("2025-12-31"), ClosedAt: &now},
		{Start: d("2026-01-01"), End: d("2026-12-31")},
	}
	vat := []periods.VATPeriod{
		{Start: d("2026-01-01"), End: d("2026-03-31"), FiledAt: &now},
		{Start: d("2026-04-01"), End: d("2026-06-30")},
	}
	l := periods.LockOf(years, vat)
	assert.Equal(t, dp("2025-12-31"), l.YearsTo)
	assert.Equal(t, dp("2026-03-31"), l.VATTo)
}

func TestFrequency_valid(t *testing.T) {
	for _, f := range []periods.Frequency{periods.Monthly, periods.Quarterly, periods.Yearly} {
		assert.True(t, f.Valid())
	}
	assert.False(t, periods.Frequency("weekly").Valid())
}

func TestPlanYears_makes_calendar_years_from_the_first_day(t *testing.T) {
	add, drop := periods.PlanYears(d("2024-03-15"), 1, nil, d("2026-02-01"))
	assert.Empty(t, drop)
	assert.Equal(t, []string{"2024-03-15..2024-12-31", "2025-01-01..2025-12-31", "2026-01-01..2026-12-31"}, ranges(add))
}

func TestPlanYears_adds_only_what_is_missing(t *testing.T) {
	have := []periods.Year{{ID: "a", Start: d("2025-01-01"), End: d("2025-12-31")}}
	add, drop := periods.PlanYears(d("2025-01-01"), 1, have, d("2027-01-01"))
	assert.Empty(t, drop)
	assert.Equal(t, []string{"2026-01-01..2026-12-31", "2027-01-01..2027-12-31"}, ranges(add))
}

func TestPlanYears_moves_an_open_first_year_back_to_an_earlier_first_day(t *testing.T) {
	have := []periods.Year{{ID: "a", Start: d("2025-06-01"), End: d("2025-12-31")}}
	add, drop := periods.PlanYears(d("2025-02-01"), 1, have, d("2025-07-01"))
	assert.Equal(t, []string{"a"}, drop)
	assert.Equal(t, []string{"2025-02-01..2025-12-31"}, ranges(add))
}

func TestPlanYears_keeps_closed_years_and_continues_after_them(t *testing.T) {
	now := d("2026-01-10")
	have := []periods.Year{{ID: "a", Start: d("2025-06-01"), End: d("2025-12-31"), ClosedAt: &now}}
	add, drop := periods.PlanYears(d("2024-01-01"), 1, have, d("2026-01-10"))
	assert.Empty(t, drop)
	assert.Equal(t, []string{"2026-01-01..2026-12-31"}, ranges(add))
}

func TestPlanVAT_quarters_from_the_first_day(t *testing.T) {
	add, drop := periods.PlanVAT(periods.Quarterly, d("2026-02-10"), nil, d("2026-08-01"))
	assert.Empty(t, drop)
	assert.Equal(t, []string{"2026-02-10..2026-03-31", "2026-04-01..2026-06-30", "2026-07-01..2026-09-30"}, ranges(add))
}

func TestPlanVAT_months_and_years(t *testing.T) {
	add, _ := periods.PlanVAT(periods.Monthly, d("2026-01-01"), nil, d("2026-02-15"))
	assert.Equal(t, []string{"2026-01-01..2026-01-31", "2026-02-01..2026-02-28"}, ranges(add))
	add, _ = periods.PlanVAT(periods.Yearly, d("2025-05-01"), nil, d("2026-02-15"))
	assert.Equal(t, []string{"2025-05-01..2025-12-31", "2026-01-01..2026-12-31"}, ranges(add))
}

func TestPlanVAT_changing_frequency_replaces_unfiled_periods_after_the_last_filed_one(t *testing.T) {
	now := d("2026-04-20")
	have := []periods.VATPeriod{
		{ID: "q1", Start: d("2026-01-01"), End: d("2026-03-31"), FiledAt: &now},
		{ID: "q2", Start: d("2026-04-01"), End: d("2026-06-30"), Frequency: periods.Quarterly},
	}
	add, drop := periods.PlanVAT(periods.Monthly, d("2026-01-01"), have, d("2026-05-02"))
	assert.Equal(t, []string{"q2"}, drop)
	assert.Equal(t, []string{"2026-04-01..2026-04-30", "2026-05-01..2026-05-31"}, ranges(add))
}

func TestPlanVAT_keeps_open_periods_before_a_filed_one(t *testing.T) {
	now := d("2026-04-20")
	have := []periods.VATPeriod{
		{ID: "q4", Start: d("2025-10-01"), End: d("2025-12-31"), Frequency: periods.Quarterly},
		{ID: "q1", Start: d("2026-01-01"), End: d("2026-03-31"), Frequency: periods.Quarterly, FiledAt: &now},
	}
	add, drop := periods.PlanVAT(periods.Quarterly, d("2025-10-01"), have, d("2026-04-20"))
	assert.Empty(t, drop)
	assert.Equal(t, []string{"2026-04-01..2026-06-30"}, ranges(add))
}

func TestPlanYears_keeps_open_years_before_a_closed_one(t *testing.T) {
	now := d("2026-04-20")
	have := []periods.Year{
		{ID: "y24", Start: d("2024-01-01"), End: d("2024-12-31")},
		{ID: "y25", Start: d("2025-01-01"), End: d("2025-12-31"), ClosedAt: &now},
	}
	_, drop := periods.PlanYears(d("2024-01-01"), 1, have, d("2026-04-20"))
	assert.Empty(t, drop)
}

func TestPlanVAT_same_frequency_changes_nothing(t *testing.T) {
	have := []periods.VATPeriod{{ID: "q1", Start: d("2026-01-01"), End: d("2026-03-31"), Frequency: periods.Quarterly}}
	add, drop := periods.PlanVAT(periods.Quarterly, d("2026-01-01"), have, d("2026-03-02"))
	assert.Empty(t, add)
	assert.Empty(t, drop)
}

func TestPlanVAT_a_late_first_period_of_another_frequency_is_replaced(t *testing.T) {
	have := []periods.VATPeriod{{ID: "q", Start: d("2026-11-01"), End: d("2026-12-31"), Frequency: periods.Quarterly}}
	add, drop := periods.PlanVAT(periods.Yearly, d("2026-11-01"), have, d("2026-11-20"))
	assert.Equal(t, []string{"q"}, drop)
	require.Len(t, add, 1)
	assert.Equal(t, periods.Yearly, add[0].Frequency)
}

func closedYears() []periods.Year {
	now := d("2026-02-01")
	return []periods.Year{
		{ID: "y24", Start: d("2024-01-01"), End: d("2024-12-31"), ClosedAt: &now},
		{ID: "y25", Start: d("2025-01-01"), End: d("2025-12-31")},
		{ID: "y26", Start: d("2026-01-01"), End: d("2026-12-31")},
	}
}

func TestCanClose_needs_the_year_over_and_every_earlier_year_closed(t *testing.T) {
	ys := closedYears()
	today := d("2026-05-01")
	assert.ErrorIs(t, periods.CanClose(ys, "y24", today), periods.ErrYearClosed)
	assert.NoError(t, periods.CanClose(ys, "y25", today))
	assert.ErrorIs(t, periods.CanClose(ys, "y26", today), periods.ErrYearNotOver)
	assert.ErrorIs(t, periods.CanClose(ys, "nope", today), periods.ErrYearNotFound)

	ys[0].ClosedAt = nil
	assert.ErrorIs(t, periods.CanClose(ys, "y25", today), periods.ErrEarlierYearOpen)
}

func TestCanReopen_only_the_latest_closed_year_without_filed_vat_periods(t *testing.T) {
	ys := closedYears()
	assert.NoError(t, periods.CanReopen(ys, nil, "y24"))
	assert.ErrorIs(t, periods.CanReopen(ys, nil, "y25"), periods.ErrYearOpen)

	now := d("2026-03-01")
	ys[1].ClosedAt = &now
	assert.ErrorIs(t, periods.CanReopen(ys, nil, "y24"), periods.ErrLaterYearClosed)
	assert.NoError(t, periods.CanReopen(ys, nil, "y25"))

	filed := []periods.VATPeriod{{Start: d("2025-10-01"), End: d("2025-12-31"), FiledAt: &now}}
	assert.ErrorIs(t, periods.CanReopen(ys, filed, "y25"), periods.ErrVATFiledInYear)
	filedLater := []periods.VATPeriod{{Start: d("2026-01-01"), End: d("2026-03-31"), FiledAt: &now}}
	assert.NoError(t, periods.CanReopen(ys, filedLater, "y25"))
}

func TestClosingLines_move_the_years_result_to_the_result_account(t *testing.T) {
	bal := []periods.AccountBalance{
		{AccountID: "rev", BalanceMinor: -10000},
		{AccountID: "exp", BalanceMinor: 6000},
		{AccountID: "zero", BalanceMinor: 0},
	}
	lines, result := periods.ClosingLines(bal, "res")
	assert.Equal(t, int64(4000), result)
	require.Len(t, lines, 3)
	assert.Equal(t, "rev", lines[0].AccountID)
	assert.Equal(t, int64(10000), lines[0].AmountMinor)
	assert.Equal(t, "exp", lines[1].AccountID)
	assert.Equal(t, int64(-6000), lines[1].AmountMinor)
	assert.Equal(t, "res", lines[2].AccountID)
	assert.Equal(t, int64(-4000), lines[2].AmountMinor)
}

func TestClosingLines_without_movement_is_empty(t *testing.T) {
	lines, result := periods.ClosingLines([]periods.AccountBalance{{AccountID: "rev"}}, "res")
	assert.Empty(t, lines)
	assert.Zero(t, result)
}

func TestYearOf(t *testing.T) {
	ys := closedYears()
	y := periods.YearOf(ys, d("2025-07-01"))
	require.NotNil(t, y)
	assert.Equal(t, "y25", y.ID)
	assert.Nil(t, periods.YearOf(ys, d("2023-07-01")))
}

func TestPlanYears_from_a_start_month(t *testing.T) {
	add, drop := periods.PlanYears(d("2025-03-15"), 7, nil, d("2026-08-01"))
	assert.Empty(t, drop)
	assert.Equal(t, []string{"2025-03-15..2025-06-30", "2025-07-01..2026-06-30", "2026-07-01..2027-06-30"}, ranges(add),
		"a short first year up to the start month, then whole years from it")
}

func TestPlanYears_a_new_start_month_replaces_open_years_after_the_closed_ones(t *testing.T) {
	have := []periods.Year{
		{ID: "y24", Start: d("2024-01-01"), End: d("2024-12-31"), ClosedAt: dp("2025-02-01")},
		{ID: "y25", Start: d("2025-01-01"), End: d("2025-12-31")},
		{ID: "y26", Start: d("2026-01-01"), End: d("2026-12-31")},
	}
	add, drop := periods.PlanYears(d("2024-01-01"), 4, have, d("2026-05-01"))
	assert.ElementsMatch(t, []string{"y25", "y26"}, drop, "the closed year stays")
	assert.Equal(t, []string{"2025-01-01..2025-03-31", "2025-04-01..2026-03-31", "2026-04-01..2027-03-31"}, ranges(add))
}

func TestCheckStartMonth(t *testing.T) {
	years := []periods.Year{{ID: "y25", Start: d("2025-01-01"), End: d("2025-12-31"), ClosedAt: dp("2026-02-01")}}
	vat := []periods.VATPeriod{
		{ID: "q4", Start: d("2025-10-01"), End: d("2025-12-31"), Frequency: periods.Quarterly, FiledAt: dp("2026-01-20")},
		{ID: "q1", Start: d("2026-01-01"), End: d("2026-03-31"), Frequency: periods.Quarterly, FiledAt: dp("2026-04-20")},
		{ID: "q2", Start: d("2026-04-01"), End: d("2026-06-30"), Frequency: periods.Quarterly},
	}
	first, until := d("2025-01-01"), d("2026-05-10")
	assert.NoError(t, periods.CheckStartMonth(1, first, years, vat, until))
	assert.NoError(t, periods.CheckStartMonth(4, first, years, vat, until), "a year from April starts after the filed first quarter")
	assert.ErrorIs(t, periods.CheckStartMonth(2, first, years, vat, until), periods.ErrStartSplitsVAT,
		"a year from February would split the filed first quarter")
	assert.NoError(t, periods.CheckStartMonth(5, first, years, vat, until), "the open second quarter may be split")
	assert.ErrorIs(t, periods.CheckStartMonth(0, first, years, vat, until), periods.ErrStartMonthInvalid)
	assert.ErrorIs(t, periods.CheckStartMonth(13, first, years, vat, until), periods.ErrStartMonthInvalid)
}
