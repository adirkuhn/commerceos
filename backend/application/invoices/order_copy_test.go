package invoices_test

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
)

// An invoice made from an order copies each order line as charged: the
// quantity ordered, the order line's VAT code, and its net and VAT as
// stored on the order -- never worked out again (issue #116).

// webshopOrder is the order of issue #116 (products anonymised): prices
// without VAT, all at 9%, VAT rounded per line by the webshop.
func webshopOrder() deps {
	d := newDeps()
	low := str("sales_low")
	line := func(name string, qty, net, vat int64) oms.SalesOrderLineItem {
		return oms.SalesOrderLineItem{Name: name, Quantity: qty, PriceMinorUnits: net / qty, TotalMinorUnits: net, TotalTaxMinorUnits: vat, VATCodeID: low}
	}
	shipping := line("Shipping", 1, 733, 66)
	shipping.Kind = oms.LineKindShipping
	d.orders = stubOrders{
		order: oms.SalesOrder{ID: "order-1", Number: "1001", CustomerID: str("cust-1"), CurrencyCode: "EUR",
			ShippingTotalMinorUnits: 733, TaxTotalMinorUnits: 637, TotalMinorUnits: 7724},
		lines: []oms.SalesOrderLineItem{
			line("Product A", 1, 1008, 91),
			line("Product B", 1, 825, 74),
			line("Product C", 2, 732, 66),
			line("Product D", 2, 824, 74),
			line("Product E", 5, 913, 82),
			line("Product F", 1, 450, 40),
			line("Product G", 1, 412, 37),
			line("Product H", 2, 732, 66),
			line("Product I", 1, 458, 41),
			shipping,
		},
	}
	return d
}

func TestFromOrder_CopiesTheWebshopOrderAsCharged(t *testing.T) {
	d := webshopOrder()

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	totals := inv.Totals()
	assert.Equal(t, int64(7087), totals.Net)
	assert.Equal(t, int64(637), totals.VAT, "the order's VAT, not 70.87 x 9% rounded once (6.38)")
	assert.Equal(t, int64(7724), totals.Gross, "what the customer paid")
	require.Len(t, inv.Lines, 10)
	for i, l := range inv.Lines {
		ol := d.orders.lines[i]
		assert.Equal(t, "sales_low", *l.VATCodeID, "line %d keeps the order line's code", i)
		assert.Equal(t, 900, l.VATRateBasisPoints)
		require.True(t, l.Copied(), "line %d", i)
		assert.Equal(t, ol.TotalMinorUnits, *l.NetMinor, "line %d net as charged", i)
		assert.Equal(t, ol.TotalTaxMinorUnits, *l.VATMinor, "line %d VAT as charged", i)
		assert.Equal(t, ol.Quantity*1000, l.QuantityMilli, "line %d quantity as ordered", i)
		assert.NotContains(t, l.Description, "×")
	}
	e := inv.Lines[4]
	assert.Equal(t, "Product E", e.Description)
	assert.Equal(t, int64(5000), e.QuantityMilli)
	assert.Equal(t, int64(18300), e.UnitPriceE4(inv.PricesIncludeTax), "1.83 shown, to the cent (#338)")
	assert.Equal(t, int64(913), inv.LineAmount(e))
	assert.Equal(t, int64(40), *inv.Lines[5].VATMinor, "Product F: 0.40 as charged, not 0.41")
	assert.False(t, inv.PricesIncludeTax, "the webshop's prices are without VAT")
}

// A till sale stores its lines with VAT included: the invoice shows
// prices including VAT and each line comes to what the till charged.
func TestFromOrder_ATillSaleKeepsEachLinesTotal(t *testing.T) {
	d := orderDeps()
	d.orders.order.CustomerID = nil
	d.orders.order.TotalMinorUnits = 449 + 747 + 100
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Croissant", Quantity: 1, TotalMinorUnits: 449, TotalTaxMinorUnits: 37, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		{Name: "Tea", Quantity: 3, TotalMinorUnits: 747, TotalTaxMinorUnits: 62, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		{Name: "Open item", Quantity: 1, TotalMinorUnits: 100, TotalTaxMinorUnits: 0, TotalIncludesTax: true, VATCodeID: str("sales_zero")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.True(t, inv.PricesIncludeTax)
	for i, l := range inv.Lines {
		assert.Equal(t, d.orders.lines[i].TotalMinorUnits, inv.LineAmount(l), "line %d: the till's total", i)
		assert.Equal(t, d.orders.lines[i].TotalTaxMinorUnits, *l.VATMinor, "line %d: the till's VAT", i)
	}
	assert.Equal(t, int64(3000), inv.Lines[1].QuantityMilli, "3 teas, not one lot")
	assert.Equal(t, int64(249), inv.Lines[1].UnitPriceMinor)
	totals := inv.Totals()
	assert.Equal(t, int64(1296), totals.Gross)
	assert.Equal(t, []invoices.RateTotal{{RateBasisPoints: 900, Net: 449 + 747 - 99, VAT: 99}, {RateBasisPoints: 0, Net: 100}}, totals.ByRate)
}

// The VAT a line charged need not be its code's rate to the cent: the code
// is the order line's, the VAT the one charged.
func TestFromOrder_ALineWhoseVATIsNotExactlyItsRateKeepsBoth(t *testing.T) {
	d := orderDeps()
	d.orders.order.TotalMinorUnits = 200
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Sample", Quantity: 2, TotalMinorUnits: 200, TotalTaxMinorUnits: 18, TotalIncludesTax: true, VATCodeID: str("sales_low")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	l := inv.Lines[0]
	assert.Equal(t, "sales_low", *l.VATCodeID, "9% kept, not inferred from 0.18 on 1.82")
	assert.Equal(t, 900, l.VATRateBasisPoints)
	assert.Equal(t, int64(18), *l.VATMinor)
	assert.Equal(t, int64(182), *l.NetMinor)
	assert.Equal(t, int64(200), inv.Totals().Gross)
	assert.Equal(t, int64(18), inv.Totals().VAT)
}

// Shipping and fees are copied like goods, each under its own code and
// amounts -- a shipping price stored with VAT on an order without it too.
func TestFromOrder_ShippingAndFeesAreCopiedAsCharged(t *testing.T) {
	d := orderDeps()
	d.orders.order.TotalMinorUnits = 2180 + 545 + 121
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Coffee beans", Quantity: 1, TotalMinorUnits: 2000, TotalTaxMinorUnits: 180, VATCodeID: str("sales_low")},
		{Kind: oms.LineKindShipping, Name: "PostNL", Quantity: 1, TotalMinorUnits: 545, TotalTaxMinorUnits: 45, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		{Kind: oms.LineKindFee, Quantity: 1, TotalMinorUnits: 100, TotalTaxMinorUnits: 21, VATCodeID: str("sales_high")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	require.Len(t, inv.Lines, 3)
	ship, fee := inv.Lines[1], inv.Lines[2]
	assert.Equal(t, "PostNL", ship.Description)
	assert.Equal(t, int64(500), *ship.NetMinor, "without the VAT it included")
	assert.Equal(t, int64(45), *ship.VATMinor)
	assert.Equal(t, "Fee", fee.Description, "a fee without its own name")
	assert.Equal(t, "sales_high", *fee.VATCodeID)
	assert.Equal(t, int64(100), *fee.NetMinor)
	assert.Equal(t, int64(21), *fee.VATMinor)
	assert.Equal(t, d.orders.order.TotalMinorUnits, inv.Totals().Gross)
}

// A discount line or anything else given back is copied as charged,
// negative amounts and all.
func TestFromOrder_DiscountAndNegativeLinesAreCopiedAsCharged(t *testing.T) {
	d := orderDeps()
	d.orders.order.TotalMinorUnits = 2180 - 242 - 109
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Coffee beans", Quantity: 1, TotalMinorUnits: 2000, TotalTaxMinorUnits: 180, VATCodeID: str("sales_low")},
		{Kind: oms.LineKindFee, Name: "Loyalty discount", Quantity: 1, TotalMinorUnits: -200, TotalTaxMinorUnits: -42, VATCodeID: str("sales_high")},
		{Kind: oms.LineKindFree, Name: "Returned cup", Quantity: 1, TotalMinorUnits: -100, TotalTaxMinorUnits: -9, VATCodeID: str("sales_low")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	require.Len(t, inv.Lines, 3)
	assert.Equal(t, int64(-200), *inv.Lines[1].NetMinor)
	assert.Equal(t, int64(-42), *inv.Lines[1].VATMinor)
	assert.Equal(t, int64(-200), inv.Lines[1].UnitPriceMinor)
	assert.Equal(t, int64(-100), *inv.Lines[2].NetMinor)
	assert.Equal(t, int64(-9), *inv.Lines[2].VATMinor)
	totals := inv.Totals()
	assert.Equal(t, int64(2000-200-100), totals.Net)
	assert.Equal(t, int64(180-42-9), totals.VAT)
	assert.Equal(t, d.orders.order.TotalMinorUnits, totals.Gross)
}

// An order line without a VAT code (a posting problem on the order) is
// copied without one: no code is guessed from its amounts. The draft
// needs one picked before it is issued.
func TestFromOrder_ALineWithoutACodeGetsNoneGuessed(t *testing.T) {
	d := orderDeps()
	d.orders.lines = []oms.SalesOrderLineItem{{Name: "Coffee beans", Quantity: 2, TotalMinorUnits: 2500, TotalTaxMinorUnits: 225}}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Nil(t, inv.Lines[0].VATCodeID)
	assert.Equal(t, int64(225), *inv.Lines[0].VATMinor, "still the VAT charged")
	_, err = d.service(t).Issue(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, invoices.ErrLineVATMissing)
}

// A copied line keeps its order line's code wherever the customer lives:
// the order charged that VAT.
func TestFromOrder_OSSLeavesCopiedLinesAlone(t *testing.T) {
	d := webshopOrder()
	c := d.customers["cust-1"]
	c.VATNumber, c.Billing.Country = "", "DE"
	d.customers["cust-1"] = c

	inv, err := d.service(t).WithOSS(ossOn(true)).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "sales_low", *inv.Lines[0].VATCodeID)
	assert.Equal(t, int64(7724), inv.Totals().Gross)
}

func TestUpdateDraft_ACopiedLineSavedUnchangedKeepsItsAmounts(t *testing.T) {
	d := webshopOrder()
	svc := d.service(t)
	inv, err := svc.FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	for i := range inv.Lines {
		inv.Lines[i].ID = "line-" + string(rune('a'+i))
	}
	d.repo.byID[inv.ID] = *inv
	in := draftInputOf(*inv)
	in.Reference = "changed"
	in.Lines[0].Description = "Product A, renamed"
	in.Lines[4].QuantityMilli = 4000 // Product E edited by hand

	got, err := d.service(t).UpdateDraft(shopCtx(), inv.ID, in)

	require.NoError(t, err)
	assert.True(t, got.Lines[0].Copied(), "renamed only")
	assert.Equal(t, "line-a", got.Lines[0].ID, "the same line")
	assert.Equal(t, int64(1008), *got.Lines[0].NetMinor)
	assert.False(t, got.Lines[4].Copied(), "edited: worked out from 4 x 1.83 again")
	assert.Equal(t, int64(732), got.LineAmount(got.Lines[4]))
	assert.True(t, got.Lines[5].Copied())
	assert.Equal(t, int64(7087-913+732), got.Totals().Net)
}

func TestUpdateDraft_LinesWithoutOrWithAForeignIDAreTypedByHand(t *testing.T) {
	d := webshopOrder()
	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	inv.Lines[0].ID = "line-a"
	d.repo.byID[inv.ID] = *inv
	in := draftInputOf(*inv)
	in.Lines = in.Lines[:2]
	in.Lines[0].ID = ""
	in.Lines[1].ID = "another-invoices-line"

	got, err := d.service(t).UpdateDraft(shopCtx(), inv.ID, in)

	require.NoError(t, err)
	assert.False(t, got.Lines[0].Copied())
	assert.False(t, got.Lines[1].Copied())
	assert.Empty(t, got.Lines[1].ID, "an id that is not the draft's is not taken")
}

// Showing the prices the other way keeps the amounts; the unit price
// shown follows.
func TestUpdateDraft_SwitchingPricesIncludingVATKeepsCopiedAmounts(t *testing.T) {
	d := webshopOrder()
	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	for i := range inv.Lines {
		inv.Lines[i].ID = "line-" + string(rune('a'+i))
	}
	d.repo.byID[inv.ID] = *inv
	in := draftInputOf(*inv)
	in.PricesIncludeTax = true

	got, err := d.service(t).UpdateDraft(shopCtx(), inv.ID, in)

	require.NoError(t, err)
	assert.True(t, got.Lines[4].Copied())
	assert.Equal(t, int64(199), got.Lines[4].UnitPriceMinor, "9.95 / 5")
	assert.Equal(t, int64(995), got.LineAmount(got.Lines[4]))
	assert.Equal(t, int64(7724), got.Totals().Gross)
}

func TestCreateCreditNote_OfACopiedInvoiceCreditsExactlyItsAmounts(t *testing.T) {
	d := webshopOrder()
	svc := d.service(t)
	inv, err := svc.FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	_, err = d.service(t).Issue(shopCtx(), inv.ID)
	require.NoError(t, err)

	note, err := d.service(t).CreateCreditNote(shopCtx(), inv.ID)

	require.NoError(t, err)
	totals := note.Totals()
	assert.Equal(t, int64(-7724), totals.Gross)
	assert.Equal(t, int64(-637), totals.VAT)
	assert.Equal(t, int64(-82), *note.Lines[4].VATMinor)
}

// For any order: the invoice comes to the order's total, and its VAT per
// rate to the order lines' VAT.
func TestFromOrder_AnyOrderInvoicesToItsTotal(t *testing.T) {
	r := rand.New(rand.NewSource(116))
	codes := []struct {
		id   string
		rate int64
	}{{"sales_low", 900}, {"sales_high", 2100}, {"sales_zero", 0}}
	kinds := []oms.LineKind{"", oms.LineKindProduct, oms.LineKindFree, oms.LineKindShipping, oms.LineKindFee}
	for run := 0; run < 300; run++ {
		d := orderDeps()
		d.orders.order.TotalMinorUnits = 0
		d.orders.lines = nil
		vatByRate := map[int]int64{}
		for n := 1 + r.Intn(12); n > 0; n-- {
			c := codes[r.Intn(len(codes))]
			qty := int64(1 + r.Intn(9))
			unit := int64(r.Intn(5000)) + 1
			if r.Intn(10) == 0 {
				unit = -unit
			}
			total := qty*unit - int64(r.Intn(100)) // a discount spread over the line
			incl := r.Intn(2) == 0
			var tax int64
			if incl {
				tax = roundHalfAway(total*c.rate, 10000+c.rate) + int64(r.Intn(3)-1)
			} else {
				tax = roundHalfAway(total*c.rate, 10000) + int64(r.Intn(3)-1)
			}
			if c.rate == 0 {
				tax = 0
			}
			li := oms.SalesOrderLineItem{Name: "Item", Kind: kinds[r.Intn(len(kinds))], Quantity: qty, TotalMinorUnits: total,
				TotalTaxMinorUnits: tax, TotalIncludesTax: incl, VATCodeID: str(c.id)}
			d.orders.lines = append(d.orders.lines, li)
			d.orders.order.TotalMinorUnits += li.TotalInclTax()
			vatByRate[int(c.rate)] += tax
		}

		inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

		require.NoError(t, err, "run %d", run)
		totals := inv.Totals()
		require.Equal(t, d.orders.order.TotalMinorUnits, totals.Gross, "run %d", run)
		got := map[int]int64{}
		for _, rt := range totals.ByRate {
			got[rt.RateBasisPoints] += rt.VAT
		}
		for rate, v := range vatByRate {
			require.Equal(t, v, got[rate], "run %d rate %d", run, rate)
		}
		for _, l := range inv.Lines {
			require.False(t, strings.Contains(l.Description, "×"), "run %d", run)
		}
	}
}

func roundHalfAway(n, d int64) int64 {
	if n < 0 {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

// draftInputOf is a saved draft as the editor sends it back.
func draftInputOf(inv invoices.Invoice) appinvoices.DraftInput {
	in := appinvoices.DraftInput{CustomerID: inv.CustomerID, BillTo: &inv.BillTo, Reference: inv.Reference, Currency: inv.Currency,
		PricesIncludeTax: inv.PricesIncludeTax, Language: inv.Language, WorkflowID: inv.WorkflowID}
	for _, l := range inv.Lines {
		in.Lines = append(in.Lines, appinvoices.LineInput{ID: l.ID, Description: l.Description, QuantityMilli: l.QuantityMilli,
			UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID, ProductID: l.ProductID, SKUID: l.SKUID, LedgerAccountID: l.LedgerAccountID})
	}
	return in
}
