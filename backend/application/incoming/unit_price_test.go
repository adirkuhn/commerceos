package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

// A line's exact unit price (1.879) wins over its price in cents and is
// what the totals use; the document can be booked with it.
func TestUpdate_TakesTheExactUnitPrice(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", nil)
	require.NoError(t, err)

	in := filled()
	in.Kind, in.PricesIncludeTax = incoming.Receipt, true
	exact := int64(18790)
	in.Lines[0].QuantityMilli, in.Lines[0].UnitPriceMinor, in.Lines[0].UnitPriceE4 = 40250, 999, &exact
	got, err := d.svc(t).Update(shopCtx(), doc.ID, in)
	require.NoError(t, err)
	assert.Equal(t, int64(18790), got.Lines[0].UnitPriceE4())
	assert.Equal(t, int64(188), got.Lines[0].UnitPriceMinor)
	tot := got.Totals()
	assert.Equal(t, []int64{7563, 1313, 6250}, []int64{tot.Gross, tot.VAT, tot.Net})

	booked, err := d.svc(t).Book(shopCtx(), doc.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(18790), booked.Lines[0].UnitPriceE4())
	assert.Equal(t, int64(7563), booked.Totals().Gross)
}

// A client sending only the price in cents works as before.
func TestUpdate_PriceInCentsOnly(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
	require.NoError(t, err)
	got, err := d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)
	assert.Equal(t, int64(100000), got.Lines[0].UnitPriceE4())
	assert.Equal(t, int64(0), got.Lines[0].UnitPriceFractionE4)
}
