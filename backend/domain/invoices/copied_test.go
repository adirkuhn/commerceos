package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// copied is a line copied from an order line: quantity and the amounts as
// the order charged them.
func copied(desc string, qty int64, net, vat int64, rate int, inclusive bool) invoices.Line {
	l := invoices.Line{Description: desc, QuantityMilli: qty * 1000, VATCodeID: ptr("vat"), VATRateBasisPoints: rate}
	l.SetCopied(net, vat, inclusive)
	return l
}

func TestLine_SetCopiedKeepsTheAmountsAndAUnitPriceToShow(t *testing.T) {
	l := copied("Product E", 5, 913, 82, 900, false)

	assert.True(t, l.Copied())
	assert.Equal(t, int64(913), *l.NetMinor)
	assert.Equal(t, int64(82), *l.VATMinor)
	assert.Equal(t, int64(5000), l.QuantityMilli, "the quantity as ordered")
	assert.Equal(t, int64(183), l.UnitPriceMinor, "9.13 / 5 = 1.826, kept rounded for a by-hand edit")
	assert.Equal(t, int64(18300), l.UnitPriceE4(false), "1.83 shown: to the cent (#338)")
	assert.Equal(t, int64(913), l.AmountAt(false), "the amount is the one charged, not 5 x 1.83")
	assert.Equal(t, int64(995), l.AmountAt(true))
	assert.Equal(t, int64(19900), l.UnitPriceE4(true), "9.95 / 5")

	hand := line("x", 2000, 1250, 2100)
	assert.False(t, hand.Copied())
	assert.Equal(t, int64(2500), hand.AmountAt(true))
	assert.Equal(t, int64(125000), hand.UnitPriceE4(true))
}

func TestTotals_CopiedLinesAreSummedAsStored(t *testing.T) {
	// The webshop order of issue #116: all 9%, VAT rounded per line.
	inv := draft(
		copied("Product A", 1, 1008, 91, 900, false),
		copied("Product B", 1, 825, 74, 900, false),
		copied("Product C", 2, 732, 66, 900, false),
		copied("Product D", 2, 824, 74, 900, false),
		copied("Product E", 5, 913, 82, 900, false),
		copied("Product F", 1, 450, 40, 900, false),
		copied("Product G", 1, 412, 37, 900, false),
		copied("Product H", 2, 732, 66, 900, false),
		copied("Product I", 1, 458, 41, 900, false),
		copied("Shipping", 1, 733, 66, 900, false),
	)

	got := inv.Totals()

	assert.Equal(t, int64(7087), got.Net)
	assert.Equal(t, int64(637), got.VAT, "the order's VAT, not 70.87 x 9% = 6.38")
	assert.Equal(t, int64(7724), got.Gross)
	assert.Equal(t, []invoices.RateTotal{{RateBasisPoints: 900, Net: 7087, VAT: 637}}, got.ByRate)

	inv.PricesIncludeTax = true
	assert.Equal(t, got, inv.Totals(), "the same whichever way the prices are shown")
}

func TestTotals_MixedCopiedAndHandMadeLines(t *testing.T) {
	inv := draft(
		copied("Copied 9%", 1, 450, 40, 900, false),
		line("By hand 9%", 1000, 333, 900),
		line("By hand 9% too", 1000, 333, 900),
		copied("Copied 21%", 1, 1000, 211, 2100, false),
		line("By hand 21%", 1000, 999, 2100),
	)

	got := inv.Totals()

	// 9%: hand-made 6.66 -> VAT 0.5994 -> 0.60 once for the rate, plus
	// the copied 4.50 + 0.40. 21%: 9.99 -> 2.0979 -> 2.10, plus 10.00 + 2.11.
	require.Len(t, got.ByRate, 2)
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 900, Net: 450 + 666, VAT: 40 + 60}, got.ByRate[0])
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 2100, Net: 1000 + 999, VAT: 211 + 210}, got.ByRate[1])
	assert.Equal(t, got.ByRate[0].Net+got.ByRate[1].Net, got.Net)
	assert.Equal(t, got.ByRate[0].VAT+got.ByRate[1].VAT, got.VAT)
	assert.Equal(t, got.Net+got.VAT, got.Gross)

	inv.PricesIncludeTax = true
	incl := inv.Totals()
	// Hand-made 9% now 6.66 including VAT: 0.55 VAT; the copied line stays.
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 900, Net: 450 + 611, VAT: 40 + 55}, incl.ByRate[0])
}

func TestKeepCopied_AnUnchangedLineKeepsItsAmounts(t *testing.T) {
	prev := copied("Product E", 5, 913, 82, 900, false)
	next := prev
	next.NetMinor, next.VATMinor = nil, nil
	next.Description = "Product E, blue" // wording is not an amount

	got := invoices.KeepCopied(prev, next)

	require.True(t, got.Copied())
	assert.Equal(t, int64(913), *got.NetMinor)
	assert.Equal(t, int64(82), *got.VATMinor)
	assert.Equal(t, "Product E, blue", got.Description)
}

func TestKeepCopied_EditingQuantityPriceOrCodeClearsTheAmounts(t *testing.T) {
	prev := copied("Product E", 5, 913, 82, 900, false)
	edits := map[string]func(l *invoices.Line){
		"quantity":   func(l *invoices.Line) { l.QuantityMilli = 4000 },
		"unit price": func(l *invoices.Line) { l.UnitPriceMinor = 200 },
		"VAT code":   func(l *invoices.Line) { l.VATCodeID = ptr("other") },
		"no code":    func(l *invoices.Line) { l.VATCodeID = nil },
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			next := prev
			next.NetMinor, next.VATMinor = nil, nil
			edit(&next)

			got := invoices.KeepCopied(prev, next)

			assert.False(t, got.Copied(), "worked out again from quantity x price")
			assert.Nil(t, got.NetMinor)
			assert.Nil(t, got.VATMinor)
		})
	}
	hand := line("x", 1000, 100, 900)
	assert.False(t, invoices.KeepCopied(hand, hand).Copied(), "a hand-made line has nothing to keep")
}

func TestCreditNote_OfACopiedInvoiceNegatesTheStoredAmounts(t *testing.T) {
	inv := draft(
		copied("Product E", 5, 913, 82, 900, false),
		copied("Product F", 1, 450, 40, 900, false),
		line("By hand", 1000, 333, 900),
	)
	inv.ID = "inv-1"
	require.NoError(t, inv.Issue("2026-0001", day))

	note, err := inv.CreditNote()

	require.NoError(t, err)
	require.Len(t, note.Lines, 3)
	assert.Equal(t, int64(-913), *note.Lines[0].NetMinor)
	assert.Equal(t, int64(-82), *note.Lines[0].VATMinor)
	assert.Equal(t, int64(-5000), note.Lines[0].QuantityMilli)
	assert.Equal(t, int64(-450), *note.Lines[1].NetMinor)
	assert.Equal(t, int64(-40), *note.Lines[1].VATMinor)
	assert.False(t, note.Lines[2].Copied())
	assert.NotSame(t, inv.Lines[0].NetMinor, note.Lines[0].NetMinor, "shares nothing with the invoice")
	want, got := inv.Totals(), note.Totals()
	assert.Equal(t, -want.Net, got.Net)
	assert.Equal(t, -want.VAT, got.VAT)
	assert.Equal(t, -want.Gross, got.Gross)
	require.NoError(t, invoices.CheckCredit(inv, note))
}

func TestZeroRatedLines_CountsACopiedLineByItsAmount(t *testing.T) {
	zero := copied("Gift card", 1, 500, 0, 0, false)
	zero.VATCodeID = ptr("zero")
	free := copied("Free sample", 1, 0, 0, 0, false)
	inv := draft(zero, free)

	assert.Equal(t, 1, inv.ZeroRatedLines(nil))
}

func TestDecimalE4(t *testing.T) {
	assert.Equal(t, "1.826", invoices.DecimalE4(18260))
	assert.Equal(t, "3.66", invoices.DecimalE4(36600))
	assert.Equal(t, "0.00", invoices.DecimalE4(0))
	assert.Equal(t, "-2.00", invoices.DecimalE4(-20000))
	assert.Equal(t, "0.1234", invoices.DecimalE4(1234))
	assert.Equal(t, "-0.05", invoices.DecimalE4(-500))
}

// #340: the editor may send the unit price it loaded, from before
// "prices include VAT" was switched: the line is not edited by that.
func TestKeepCopied_APriceFromEitherSideOfTheVATSwitchKeepsTheAmounts(t *testing.T) {
	for _, qty := range []int64{3, -3} {
		prev := copied("Product A", qty, 955*sign(qty), 86*sign(qty), 900, true) // stored at the incl. VAT price
		for name, price := range map[string]int64{"excl. VAT": 318, "incl. VAT": 347} {
			next := prev
			next.NetMinor, next.VATMinor = nil, nil
			next.UnitPriceMinor = price

			got := invoices.KeepCopied(prev, next)

			require.True(t, got.Copied(), "qty %d, %s", qty, name)
			assert.Equal(t, 955*sign(qty), *got.NetMinor)
			assert.Equal(t, 86*sign(qty), *got.VATMinor)
		}
	}
}

func sign(n int64) int64 {
	if n < 0 {
		return -1
	}
	return 1
}

// #338: a sales invoice shows its unit prices to the cent. The line keeps
// the amount charged; 3 x 3.18 still totals 9.55.
func TestLine_ACopiedLineShowsItsUnitPriceToTheCent(t *testing.T) {
	a := copied("Product A", 3, 955, 86, 900, false)
	assert.Equal(t, int64(31800), a.UnitPriceE4(false), "9.55 / 3 = 3.1833 shows 3.18")
	assert.Equal(t, "3.18", invoices.DecimalE4(a.UnitPriceE4(false)))
	assert.Equal(t, int64(955), a.AmountAt(false), "the total is the amount charged")
	assert.Equal(t, int64(318), a.UnitPriceMinor)

	b := copied("Product B", 3, 377, 34, 900, false)
	assert.Equal(t, "1.26", invoices.DecimalE4(b.UnitPriceE4(false)), "3.77 / 3 = 1.2567")
	assert.Equal(t, int64(377), b.AmountAt(false))

	// A credit note: negative quantity, same rule.
	c := invoices.Line{Description: "Product A", QuantityMilli: -3000, VATCodeID: ptr("vat"), VATRateBasisPoints: 900}
	c.SetCopied(-955, -86, false)
	assert.Equal(t, "3.18", invoices.DecimalE4(c.UnitPriceE4(false)), "-9.55 / -3")
	assert.Equal(t, int64(-955), c.AmountAt(false))

	// Saving it unchanged, with the price shown, keeps the amounts.
	next := invoices.Line{Description: "Product A", QuantityMilli: 3000, UnitPriceMinor: 318, VATCodeID: ptr("vat"), VATRateBasisPoints: 900}
	kept := invoices.KeepCopied(a, next)
	require.True(t, kept.Copied())
	assert.Equal(t, int64(955), *kept.NetMinor)
	assert.Equal(t, int64(86), *kept.VATMinor)
}
