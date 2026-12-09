package statements_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/statements"
)

func ymd(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestOpenYears_splitsTheResultPerYearNewestFirst(t *testing.T) {
	years := []journal.YearResult{
		// Debit positive, as the journal holds them: a profit is a credit.
		{Start: ymd(2025, 1, 1), End: ymd(2025, 12, 31), Amounts: []int64{-600, -600}},
		{Start: ymd(2026, 1, 1), End: ymd(2026, 12, 31), Amounts: []int64{0, -800}},
		// Closed: its closing entry brought it back to zero on every date.
		{Start: ymd(2024, 1, 1), End: ymd(2024, 12, 31), Amounts: []int64{0, 0}},
	}
	got := statements.OpenYears(years)
	require.Len(t, got, 2, "a year at zero on every date is closed and left out")
	assert.Equal(t, "2026", got[0].Label)
	assert.Equal(t, []int64{0, 800}, got[0].Amounts, "a profit shows as positive, like the credit side")
	assert.Equal(t, "2025", got[1].Label)
	assert.Equal(t, []int64{600, 600}, got[1].Amounts)
}

func TestOpenYears_namesABrokenYearByBothYears(t *testing.T) {
	got := statements.OpenYears([]journal.YearResult{{Start: ymd(2025, 7, 1), End: ymd(2026, 6, 30), Amounts: []int64{-1}}})
	require.Len(t, got, 1)
	assert.Equal(t, "2025/2026", got[0].Label)
	assert.Equal(t, ymd(2025, 7, 1), got[0].Start)
	assert.Equal(t, ymd(2026, 6, 30), got[0].End)
}

func TestBalanceSheet_openYearsAddUpToTheResult(t *testing.T) {
	d := ymd(2026, 6, 30)
	bs := statements.NewBalanceSheet([]time.Time{d}, chart, headings, now)
	bs.SplitResult([]journal.YearResult{
		{Start: ymd(2025, 1, 1), End: ymd(2025, 12, 31), Amounts: []int64{-1000}},
		{Start: ymd(2026, 1, 1), End: ymd(2026, 12, 31), Amounts: []int64{-400}},
	})
	require.Len(t, bs.OpenYears, 2)
	var sum int64
	for _, y := range bs.OpenYears {
		sum += y.Amounts[0]
	}
	assert.Equal(t, bs.Result[0], sum)
}
