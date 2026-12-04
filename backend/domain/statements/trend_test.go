package statements_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/statements"
)

func rng(from, to string) statements.Range { return statements.Range{From: on(from), To: on(to)} }

func TestSplitRange_months(t *testing.T) {
	got, err := statements.SplitRange(rng("2026-01-15", "2026-03-10"), statements.Month)
	require.NoError(t, err)
	assert.Equal(t, []statements.Range{
		rng("2026-01-15", "2026-01-31"), rng("2026-02-01", "2026-02-28"), rng("2026-03-01", "2026-03-10"),
	}, got)
}

func TestSplitRange_quarters(t *testing.T) {
	got, err := statements.SplitRange(rng("2026-02-01", "2026-12-31"), statements.Quarter)
	require.NoError(t, err)
	assert.Equal(t, []statements.Range{
		rng("2026-02-01", "2026-03-31"), rng("2026-04-01", "2026-06-30"), rng("2026-07-01", "2026-09-30"), rng("2026-10-01", "2026-12-31"),
	}, got)
}

func TestSplitRange_errors(t *testing.T) {
	_, err := statements.SplitRange(rng("2026-01-01", "2026-12-31"), "week")
	assert.ErrorIs(t, err, statements.ErrUnknownGrain)
	_, err = statements.SplitRange(rng("2026-02-01", "2026-01-01"), statements.Month)
	assert.ErrorIs(t, err, statements.ErrRangeOrder)
	_, err = statements.SplitRange(rng("2024-01-01", "2026-01-01"), statements.Month)
	assert.ErrorIs(t, err, statements.ErrTooLong)
	_, err = statements.SplitRange(rng("2024-01-01", "2025-12-31"), statements.Month)
	assert.NoError(t, err)
}

func TestYearEarlier_keepsMonthEnds(t *testing.T) {
	assert.Equal(t, []statements.Range{rng("2027-02-01", "2027-02-28"), rng("2026-01-01", "2026-01-31")},
		statements.YearEarlier([]statements.Range{rng("2028-02-01", "2028-02-29"), rng("2027-01-01", "2027-01-31")}))
}

func TestNewTrend_columnsAreBucketsThenCompared(t *testing.T) {
	buckets := []statements.Range{rng("2026-01-01", "2026-01-31"), rng("2026-02-01", "2026-02-28")}
	cmp := statements.YearEarlier(buckets)
	tr := statements.NewTrend(statements.Month, buckets, cmp, chart, headings,
		[]journal.Balance{bal("sales", 0, 0, 1000)}, []journal.Balance{bal("sales", 0, 0, 2000), bal("rent", 0, 300, 0)},
		[]journal.Balance{bal("sales", 0, 0, 500)}, nil)
	assert.Equal(t, buckets, tr.Buckets)
	assert.Equal(t, cmp, tr.Compare)
	assert.Equal(t, []int64{1000, 1700, 500, 0}, tr.Result)
	require.NotEmpty(t, tr.Sections)
	assert.Equal(t, []int64{1000, 2000, 500, 0}, tr.Sections[0].Totals)
}
