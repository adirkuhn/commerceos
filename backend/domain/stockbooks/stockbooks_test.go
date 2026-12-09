package stockbooks_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/stockbooks"
)

func cost(n int64) *int64 { return &n }

func TestValue_totalsValuedRowsAndCountsTheRest(t *testing.T) {
	day := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	v := stockbooks.Value(day, []stockbooks.Row{
		{SKUID: "a", Quantity: 4, UnitCost: cost(250)},
		{SKUID: "b", Quantity: 0, UnitCost: cost(999)},
		{SKUID: "c", Quantity: 3},
		{SKUID: "d", Quantity: -1, UnitCost: cost(100)},
	}, cost(800))
	require.Len(t, v.Rows, 3, "a SKU with nothing on hand is left out")
	assert.Equal(t, int64(900), v.Total)
	assert.Equal(t, 1, v.Unvalued)
	require.NotNil(t, v.Difference())
	assert.Equal(t, int64(100), *v.Difference())
}

func TestValuation_withoutBooksHasNoDifference(t *testing.T) {
	v := stockbooks.Value(time.Now(), []stockbooks.Row{{Quantity: 1, UnitCost: cost(5)}}, nil)
	assert.Nil(t, v.Difference())
	assert.Equal(t, int64(5), v.Total)
}
