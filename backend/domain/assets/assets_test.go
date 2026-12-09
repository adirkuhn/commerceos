package assets_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/assets"
)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func str(s string) *string { return &s }

// A van bought 15 March 2026 for 10,000.00, worth 1,000.00 after three
// years, written off from April.
func van() assets.Asset {
	a := assets.Asset{Name: " Delivery van ", AssetAccountID: "acc-asset", DepreciationAccountID: "acc-dep", ExpenseAccountID: "acc-exp",
		PurchaseDate: date(2026, 3, 15), Cost: 1000000, Residual: 100000, LifeMonths: 36, StartMonth: date(2026, 4, 20)}
	a.Normalize()
	return a
}

func TestNormalize_TrimsAndTakesTheStartsMonth(t *testing.T) {
	a := van()
	assert.Equal(t, "Delivery van", a.Name)
	assert.Equal(t, date(2026, 4, 1), a.StartMonth)
}

func TestValidate(t *testing.T) {
	require.NoError(t, van().Validate())
	cases := map[error]func(*assets.Asset){
		assets.ErrNameRequired:    func(a *assets.Asset) { a.Name = "" },
		assets.ErrCostNotPositive: func(a *assets.Asset) { a.Cost = 0 },
		assets.ErrResidualInvalid: func(a *assets.Asset) { a.Residual = a.Cost + 1 },
		assets.ErrLifeInvalid:     func(a *assets.Asset) { a.LifeMonths = 0 },
		assets.ErrStartBeforeBuy:  func(a *assets.Asset) { a.StartMonth = date(2026, 2, 1) },
		assets.ErrAccountsMissing: func(a *assets.Asset) { a.ExpenseAccountID = "" },
		assets.ErrAccountsSame:    func(a *assets.Asset) { a.ExpenseAccountID = a.AssetAccountID },
	}
	for want, change := range cases {
		a := van()
		change(&a)
		assert.ErrorIs(t, a.Validate(), want)
	}
	a := van()
	a.Residual = a.Cost
	assert.NoError(t, a.Validate(), "an asset kept at its full value writes off nothing")
}

func TestSchedule_EvenMonthsAddUpToCostLessResidual(t *testing.T) {
	s := van().Schedule()
	require.Len(t, s, 36)
	assert.Equal(t, date(2026, 4, 1), s[0].Month)
	assert.Equal(t, date(2026, 4, 30), s[0].End())
	assert.Equal(t, date(2029, 3, 1), s[35].Month)
	var sum int64
	for _, m := range s {
		assert.Equal(t, int64(25000), m.Amount)
		sum += m.Amount
	}
	assert.Equal(t, int64(900000), sum)
}

func TestSchedule_LastMonthTakesTheRoundingRest(t *testing.T) {
	a := van()
	a.Cost, a.Residual, a.LifeMonths = 100000, 0, 3 // 333.33 a month
	s := a.Schedule()
	assert.Equal(t, []int64{33333, 33333, 33334}, []int64{s[0].Amount, s[1].Amount, s[2].Amount})

	a.Cost = 200000 // 666.67 rounds up: the last month takes less
	s = a.Schedule()
	assert.Equal(t, []int64{66667, 66667, 66666}, []int64{s[0].Amount, s[1].Amount, s[2].Amount})
}

func TestDue_MonthsWhoseLastDayHasCome(t *testing.T) {
	a := van()
	assert.Empty(t, a.Due(date(2026, 4, 29)))
	assert.Len(t, a.Due(date(2026, 4, 30)), 1)
	assert.Len(t, a.Due(date(2026, 12, 31)), 9)
	assert.Len(t, a.Due(date(2035, 1, 1)), 36, "never past the useful life")
	assert.Equal(t, int64(225000), a.Accumulated(date(2026, 12, 31)))
	assert.Equal(t, int64(775000), a.BookValue(date(2026, 12, 31)))
	assert.Equal(t, int64(100000), a.BookValue(date(2035, 1, 1)), "the residual value stays")
	assert.Zero(t, a.BookValue(date(2026, 3, 1)), "not bought yet")
}

func TestMonthAt(t *testing.T) {
	a := van()
	m, ok := a.MonthAt(date(2026, 5, 17))
	require.True(t, ok)
	assert.Equal(t, date(2026, 5, 1), m.Month)
	_, ok = a.MonthAt(date(2026, 3, 1))
	assert.False(t, ok, "before the start")
	_, ok = a.MonthAt(date(2029, 4, 1))
	assert.False(t, ok, "after the useful life")
}

// Sold mid-life with a gain: written off April to September (6 x 250.00
// = 1,500.00), book value 8,500.00, sold for 9,000.00.
func TestDisposal_GainMidLife(t *testing.T) {
	a := van()
	require.NoError(t, a.Dispose(date(2026, 10, 15), 900000, str("acc-bank"), time.Now()))
	d, ok := a.Disposal()
	require.True(t, ok)
	assert.Equal(t, int64(150000), d.Accumulated, "October is not over on the 15th")
	assert.Equal(t, int64(50000), d.Result)
	assert.Len(t, a.Due(date(2030, 1, 1)), 6, "nothing written off after the disposal")
	assert.Zero(t, a.BookValue(date(2026, 10, 15)))
}

// Scrapped for nothing at a month's end: that month is written off, the
// rest of the book value is a loss.
func TestDisposal_LossWhenScrapped(t *testing.T) {
	a := van()
	require.NoError(t, a.Dispose(date(2026, 9, 30), 0, str("ignored"), time.Now()))
	assert.Nil(t, a.ProceedsAccountID, "no proceeds, no account")
	d, _ := a.Disposal()
	assert.Equal(t, int64(150000), d.Accumulated)
	assert.Equal(t, int64(-850000), d.Result)
}

func TestDispose_Refusals(t *testing.T) {
	a := van()
	assert.ErrorIs(t, a.Dispose(date(2026, 3, 1), 0, nil, time.Now()), assets.ErrDisposalDate)
	assert.ErrorIs(t, a.Dispose(date(2026, 5, 1), -1, nil, time.Now()), assets.ErrProceedsInvalid)
	assert.ErrorIs(t, a.Dispose(date(2026, 5, 1), 100, nil, time.Now()), assets.ErrProceedsAccount)
	require.NoError(t, a.Dispose(date(2026, 5, 1), 0, nil, time.Now()))
	assert.ErrorIs(t, a.Dispose(date(2026, 6, 1), 0, nil, time.Now()), assets.ErrDisposed)

	require.NoError(t, a.UndoDisposal(time.Now()))
	assert.Nil(t, a.DisposedOn)
	_, ok := a.Disposal()
	assert.False(t, ok)
	assert.ErrorIs(t, a.UndoDisposal(time.Now()), assets.ErrNotDisposed)
}

// A car bought 14 January 2025 for 15,000.00, worth 3,000.00 after five
// years, written off from the days it was had in January.
func partMonthCar() assets.Asset {
	a := assets.Asset{Name: "Car", AssetAccountID: "acc-asset", DepreciationAccountID: "acc-dep", ExpenseAccountID: "acc-exp",
		PurchaseDate: date(2025, 1, 14), Cost: 1500000, Residual: 300000, LifeMonths: 60, StartMonth: date(2025, 1, 1),
		ProrateFirstMonth: true}
	a.Normalize()
	return a
}

func TestSchedule_ProratedFirstMonthWritesOffItsDaysAndAMonthMoreTakesTheRest(t *testing.T) {
	s := partMonthCar().Schedule()
	require.Len(t, s, 61, "the part of a month left over goes in one month more")
	assert.Equal(t, date(2025, 1, 1), s[0].Month)
	assert.Equal(t, int64(11613), s[0].Amount, "20,000 a month for the 18 days of 31 from the 14th")
	assert.Equal(t, int64(20000), s[1].Amount)
	assert.Equal(t, int64(20000), s[59].Amount)
	assert.Equal(t, date(2030, 1, 1), s[60].Month)
	assert.Equal(t, int64(8387), s[60].Amount, "what the first month left")
	var sum int64
	for _, m := range s {
		sum += m.Amount
	}
	assert.Equal(t, int64(1200000), sum)
}

func TestSchedule_ProrateChangesNothingForAWholeFirstMonth(t *testing.T) {
	a := partMonthCar()
	a.PurchaseDate = date(2025, 1, 1)
	assert.Len(t, a.Schedule(), 60, "bought on the first: the month is whole")

	b := partMonthCar()
	b.StartMonth = date(2025, 2, 1)
	assert.Len(t, b.Schedule(), 60, "written off from a later month: each month is whole")
	assert.Equal(t, int64(20000), b.Schedule()[0].Amount)
}
