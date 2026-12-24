package oms_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// The issue's example (#295): 9% VAT, prices without VAT.
func exampleOrderLines() []omsDomain.SalesOrderLineItem {
	return []omsDomain.SalesOrderLineItem{
		{ID: "a", Name: "Product A", Quantity: 2, TotalMinorUnits: 2000, TotalTaxMinorUnits: 180},
		{ID: "b", Name: "Product B", Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45, RefundedQuantity: 1, RefundedAmountMinorUnits: 545},
		{ID: "s", Name: "Shipping", Kind: omsDomain.LineKindShipping, Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45},
	}
}

func TestInvoicedLines_dropsAFullyRefundedLine(t *testing.T) {
	kept := omsDomain.InvoicedLines(exampleOrderLines())
	require.Len(t, kept, 2)
	assert.Equal(t, "a", kept[0].ID)
	assert.Equal(t, "s", kept[1].ID)
	var net, vat int64
	for _, li := range kept {
		net, vat = net+li.TotalExclTax(), vat+li.TotalTaxMinorUnits
	}
	assert.Equal(t, int64(2500), net)
	assert.Equal(t, int64(225), vat)
	assert.Equal(t, int64(545), omsDomain.RefundedMinorUnits(exampleOrderLines()))
}

// 1 of 3 units refunded for an amount that does not divide evenly: what
// is left is the line's gross minus the refund, to the cent.
func TestNetOfRefunds_partOfALineKeepsTheRestToTheCent(t *testing.T) {
	for _, includesTax := range []bool{false, true} {
		li := omsDomain.SalesOrderLineItem{Quantity: 3, TotalMinorUnits: 917, TotalTaxMinorUnits: 83}
		if includesTax {
			li.TotalMinorUnits, li.TotalIncludesTax = 1000, true
		}
		li.RefundedQuantity, li.RefundedAmountMinorUnits = 1, li.RefundAmount(1)
		require.Equal(t, int64(333), li.RefundedAmountMinorUnits)

		kept := li.NetOfRefunds()
		assert.Equal(t, int64(2), kept.Quantity)
		assert.Equal(t, int64(1000-333), kept.TotalInclTax(), "includesTax=%v", includesTax)
		assert.Equal(t, int64(55), kept.TotalTaxMinorUnits, "VAT share of the refund rounded once: 83*333/1000 = 28")
		assert.Equal(t, int64(612), kept.TotalExclTax())
		assert.Equal(t, includesTax, kept.TotalIncludesTax)
		assert.Zero(t, kept.RefundedQuantity)
		assert.Zero(t, kept.RefundedAmountMinorUnits)
	}
}

func TestNetOfRefunds_aLineNeverRefundedIsAsItIs(t *testing.T) {
	li := omsDomain.SalesOrderLineItem{Quantity: 3, TotalMinorUnits: 917, TotalTaxMinorUnits: 83}
	assert.Equal(t, li, li.NetOfRefunds())
	assert.Equal(t, []omsDomain.SalesOrderLineItem{li}, omsDomain.InvoicedLines([]omsDomain.SalesOrderLineItem{li}))
	assert.Zero(t, omsDomain.RefundedMinorUnits([]omsDomain.SalesOrderLineItem{li}))
}

// A refund recorded before RefundAmount (price x quantity) may be more
// than the line charged: no more than the line is taken off.
func TestRefundedShare_neverMoreThanTheLine(t *testing.T) {
	li := omsDomain.SalesOrderLineItem{Quantity: 3, TotalMinorUnits: 900, TotalTaxMinorUnits: 81, RefundedQuantity: 2, RefundedAmountMinorUnits: 5000}
	gross, vat := li.RefundedShare()
	assert.Equal(t, int64(981), gross)
	assert.Equal(t, int64(81), vat)
	assert.Zero(t, li.NetOfRefunds().TotalInclTax())
}

// A fully refunded line gives back its whole gross even when the amount
// refunded was rounded below it.
func TestRefundedShare_fullyRefundedIsTheWholeLine(t *testing.T) {
	li := omsDomain.SalesOrderLineItem{Quantity: 3, TotalMinorUnits: 1000, TotalTaxMinorUnits: 83, TotalIncludesTax: true,
		RefundedQuantity: 3, RefundedAmountMinorUnits: 999}
	gross, vat := li.RefundedShare()
	assert.Equal(t, int64(1000), gross)
	assert.Equal(t, int64(83), vat)
	assert.True(t, li.FullyRefunded())
}

func TestOnlyRefundedGoods(t *testing.T) {
	lines := exampleOrderLines()
	assert.False(t, omsDomain.EveryGoodsLineRefunded(lines))
	lines[0].RefundedQuantity = 2
	assert.True(t, omsDomain.EveryGoodsLineRefunded(lines), "shipping alone is no sale to invoice")
	assert.False(t, omsDomain.EveryGoodsLineRefunded(nil))
	assert.False(t, omsDomain.EveryGoodsLineRefunded(lines[2:]), "an order of charges only has no goods to refund")
}
