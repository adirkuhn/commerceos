package assets_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/assets"
)

func TestRegister_MovementsOverAYear(t *testing.T) {
	kept := van() // bought 15-03-2026, 250.00 a month from April
	kept.ID = "kept"
	sold := van()
	sold.ID = "sold"
	require.NoError(t, sold.Dispose(date(2027, 2, 28), 600000, str("bank"), time.Now()))
	old := van()
	old.ID, old.PurchaseDate, old.StartMonth = "old", date(2024, 1, 1), date(2024, 1, 1)
	require.NoError(t, old.Dispose(date(2026, 6, 30), 0, nil, time.Now()))
	later := van()
	later.ID, later.PurchaseDate, later.StartMonth = "later", date(2028, 1, 5), date(2028, 1, 1)

	r := assets.NewRegister([]assets.Asset{kept, sold, old, later}, date(2027, 1, 1), date(2027, 12, 31))

	require.Len(t, r.Rows, 2, "gone before the year, or bought after it: left out")
	k := r.Rows[0]
	assert.Equal(t, int64(1000000), k.CostStart)
	assert.Equal(t, int64(225000), k.AccumulatedStart, "April to December 2026")
	assert.Equal(t, int64(300000), k.Depreciation)
	assert.Equal(t, int64(525000), k.AccumulatedEnd)
	assert.Equal(t, int64(475000), k.BookValueEnd)

	s := r.Rows[1]
	assert.Equal(t, int64(50000), s.Depreciation, "January and February")
	assert.Equal(t, int64(1000000), s.DisposedCost)
	assert.Equal(t, int64(275000), s.DisposedAccumulated)
	assert.Zero(t, s.CostEnd)
	assert.Zero(t, s.BookValueEnd)

	assert.Equal(t, int64(2000000), r.Totals.CostStart)
	assert.Equal(t, int64(350000), r.Totals.Depreciation)
	assert.Equal(t, int64(475000), r.Totals.BookValueEnd)
}

func TestRegister_AdditionWithinThePeriod(t *testing.T) {
	r := assets.NewRegister([]assets.Asset{van()}, date(2026, 1, 1), date(2026, 12, 31))
	require.Len(t, r.Rows, 1)
	assert.Zero(t, r.Rows[0].CostStart)
	assert.Equal(t, int64(1000000), r.Rows[0].Additions)
	assert.Equal(t, int64(225000), r.Rows[0].Depreciation)
}

func TestRegister_OldestPurchaseFirst(t *testing.T) {
	newer := van()
	newer.ID, newer.PurchaseDate = "newer", date(2026, 6, 1)
	older := van()
	older.ID, older.PurchaseDate = "older", date(2026, 2, 1)

	r := assets.NewRegister([]assets.Asset{newer, older}, date(2026, 1, 1), date(2026, 12, 31))

	require.Len(t, r.Rows, 2)
	assert.Equal(t, []string{"older", "newer"}, []string{r.Rows[0].Asset.ID, r.Rows[1].Asset.ID},
		"the register runs in purchase order whatever order the list came in")
}
