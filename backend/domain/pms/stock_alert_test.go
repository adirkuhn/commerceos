package pms

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStandingOf(t *testing.T) {
	assert.Equal(t, StockOut, StandingOf(0, 10))
	assert.Equal(t, StockOut, StandingOf(-2, 10))
	assert.Equal(t, StockLow, StandingOf(1, 10))
	assert.Equal(t, StockLow, StandingOf(10, 10), "at the line is low")
	assert.Equal(t, StockNormal, StandingOf(11, 10))
	assert.Equal(t, StockNormal, StandingOf(1, 0), "threshold 0: never low")
}

// #341: an alert when stock crosses a line, never while it stays below,
// again only once it went back above.
func TestStockAlertOn(t *testing.T) {
	cases := []struct {
		before, now StockStanding
		want        StockAlert
		why         string
	}{
		{StockNormal, StockLow, AlertLow, "crossing down into low"},
		{StockLow, StockLow, AlertNone, "staying low"},
		{StockLow, StockOut, AlertOut, "low to out"},
		{StockNormal, StockOut, AlertOut, "straight to 0: out only"},
		{StockOut, StockOut, AlertNone, "staying out"},
		{StockOut, StockLow, AlertNone, "restocked but still under the low line"},
		{StockLow, StockNormal, AlertNone, "restocked: armed again"},
		{StockOut, StockNormal, AlertNone, "restocked: armed again"},
		{StockNormal, StockNormal, AlertNone, "fine"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, StockAlertOn(c.before, c.now), c.why)
	}
}
