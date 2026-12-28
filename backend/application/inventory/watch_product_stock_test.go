package inventory_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// productStock is one product with a shop line of 10 and a product line
// that may override it; total is set per step.
type productStock struct {
	s pmsDomain.ProductStock
}

func (p *productStock) StockOfSKU(context.Context, string) (*pmsDomain.ProductStock, error) {
	s := p.s
	return &s, nil
}

type memStandings map[string]pmsDomain.StockStanding

func (m memStandings) Swap(_ context.Context, productID string, now pmsDomain.StockStanding) (pmsDomain.StockStanding, bool, error) {
	before, ok := m[productID]
	m[productID] = now
	return before, ok, nil
}

type watchFixture struct {
	stock     *productStock
	standings memStandings
	outbox    *eventrecordtest.Outbox
	uc        *appinventory.WatchProductStockUseCase
}

func newWatch(t *testing.T, runs int, start pmsDomain.StockStanding) *watchFixture {
	f := &watchFixture{
		stock:     &productStock{s: pmsDomain.ProductStock{ProductID: "p-1", Name: "Pão de queijo 400g", SKUCode: "PDQ-400", ImageURL: "https://img.example/pdq.jpg", Threshold: 10}},
		standings: memStandings{"p-1": start}, outbox: &eventrecordtest.Outbox{},
	}
	f.uc = appinventory.NewWatchProductStockUseCase(newMockGormDBN(t, runs), f.stock, f.standings, f.outbox, "https://admin.example/")
	return f
}

// at sets the product's total and runs one stock change of its SKU.
func (f *watchFixture) at(t *testing.T, total int64) {
	t.Helper()
	f.stock.s.Total = total
	require.NoError(t, f.uc.Execute(tenant.AsTenant(context.Background(), "tenant-1"), "sku-1"))
}

func (f *watchFixture) subjects() []string { return f.outbox.Subjects() }

const ranLow, ranOut = "inventory.product_stock.low_reached", "inventory.product_stock.out_reached"

func TestWatchProductStock_crossingDownThenStayingBelow(t *testing.T) {
	f := newWatch(t, 4, pmsDomain.StockNormal)
	f.at(t, 25)
	f.at(t, 10)
	f.at(t, 6)
	f.at(t, 3)

	require.Equal(t, []string{ranLow}, f.subjects(), "told once, at the line")
	e := f.outbox.Events[0]
	assert.Equal(t, "p-1", e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"product_name": "Pão de queijo 400g", "sku": "PDQ-400", "image_url": "https://img.example/pdq.jpg",
		"quantity": float64(10), "threshold": float64(10), "product_url": "https://admin.example/products/p-1"}, e.Data())
}

func TestWatchProductStock_restockAndCrossAgain(t *testing.T) {
	f := newWatch(t, 4, pmsDomain.StockNormal)
	f.at(t, 4)
	f.at(t, 30)
	f.at(t, 8)
	f.at(t, 0)

	assert.Equal(t, []string{ranLow, ranLow, ranOut}, f.subjects())
}

func TestWatchProductStock_straightToZeroIsOutOnly(t *testing.T) {
	f := newWatch(t, 2, pmsDomain.StockNormal)
	f.at(t, 0)
	f.at(t, 5)

	assert.Equal(t, []string{ranOut}, f.subjects(), "out only; restocked to 5 is still under the low line: nothing")
}

func TestWatchProductStock_outAgainAfterRestockAboveZero(t *testing.T) {
	f := newWatch(t, 2, pmsDomain.StockOut)
	f.at(t, 5)
	f.at(t, 0)

	assert.Equal(t, []string{ranOut}, f.subjects())
}

func TestWatchProductStock_productLineOverShopLine(t *testing.T) {
	f := newWatch(t, 2, pmsDomain.StockNormal)
	f.stock.s.Threshold = 3 // the product's own line, not the shop's 10
	f.at(t, 8)
	f.at(t, 3)

	require.Equal(t, []string{ranLow}, f.subjects())
	assert.Equal(t, float64(3), f.outbox.Events[0].Data()["quantity"])
}

func TestWatchProductStock_archivedNeverAlerts(t *testing.T) {
	f := newWatch(t, 1, pmsDomain.StockNormal)
	f.stock.s.Archived = true
	f.at(t, 0)

	assert.Empty(t, f.subjects())
	assert.Equal(t, pmsDomain.StockNormal, f.standings["p-1"])
}

// The same change told twice (an event delivered again, two SKUs of one
// sync) is one alert.
func TestWatchProductStock_toldTwiceIsOneAlert(t *testing.T) {
	f := newWatch(t, 2, pmsDomain.StockNormal)
	f.at(t, 0)
	f.at(t, 0)

	assert.Equal(t, []string{ranOut}, f.subjects())
}

// A product never recorded -- new since release -- is recorded, not told;
// one already below the line at release is recorded by the migration.
func TestWatchProductStock_neverRecordedIsOnlyRecorded(t *testing.T) {
	f := newWatch(t, 2, pmsDomain.StockNormal)
	delete(f.standings, "p-1")
	f.at(t, 0)
	f.at(t, 0)

	assert.Empty(t, f.subjects())
	assert.Equal(t, pmsDomain.StockOut, f.standings["p-1"])
}
