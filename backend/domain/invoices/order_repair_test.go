package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
)

// legacyFromOrder is an invoice as CommerceOS made it from items before
// issue #116: each line's total as its amount, VAT worked out per rate.
func legacyFromOrder(items []oms.SalesOrderLineItem, inclusive bool) invoices.Invoice {
	inv := issued()
	inv.PricesIncludeTax = inclusive
	inv.Lines = nil
	for _, li := range items {
		amount := li.TotalExclTax()
		if inclusive {
			amount = li.TotalInclTax()
		}
		inv.Lines = append(inv.Lines, line(li.Name, 1000, amount, 900))
	}
	return inv
}

func repairOrder() ([]oms.SalesOrderLineItem, int64) {
	items := []oms.SalesOrderLineItem{
		{Name: "Product A", Quantity: 1, TotalMinorUnits: 1008, TotalTaxMinorUnits: 92}, // the order VAT adds to 2.14, the invoice's 2.13
		{Name: "Product E", Quantity: 5, TotalMinorUnits: 913, TotalTaxMinorUnits: 82},
		{Name: "Product F", Quantity: 1, TotalMinorUnits: 450, TotalTaxMinorUnits: 40},
	}
	var total int64
	for _, li := range items {
		total += li.TotalInclTax()
	}
	return items, total
}

func TestMadeFromOrderLines(t *testing.T) {
	items, _ := repairOrder()
	assert.True(t, invoices.MadeFromOrderLines(legacyFromOrder(items, false), items))
	assert.True(t, invoices.MadeFromOrderLines(legacyFromOrder(items, true), items), "prices with VAT: the lines' totals with VAT")

	edited := legacyFromOrder(items, false)
	edited.Lines[1].UnitPriceMinor = 900
	assert.False(t, invoices.MadeFromOrderLines(edited, items), "an amount changed by hand")
	extra := legacyFromOrder(items, false)
	extra.Lines = append(extra.Lines, line("Added by hand", 1000, 63, 900))
	assert.False(t, invoices.MadeFromOrderLines(extra, items), "a line added by hand")
	fewer := legacyFromOrder(items, false)
	fewer.Lines = fewer.Lines[:2]
	assert.False(t, invoices.MadeFromOrderLines(fewer, items))
	renamed := legacyFromOrder(items, false)
	renamed.Lines[0].Description = "Reworded"
	assert.True(t, invoices.MadeFromOrderLines(renamed, items), "wording is not an amount")
	copied := legacyFromOrder(items, false)
	copied.Lines[0].SetCopied(1008, 91, false)
	assert.False(t, invoices.MadeFromOrderLines(copied, items), "made after the fix: copied already")
}

func TestPlanRepair(t *testing.T) {
	items, total := repairOrder()
	open := legacyFromOrder(items, false)
	sent := legacyFromOrder(items, false)
	sentAt := day
	sent.SentAt = &sentAt
	credited := legacyFromOrder(items, false)
	credited.CreditNotes = []invoices.CreditNoteRef{{GrossMinor: -100}}
	edited := legacyFromOrder(items, false)
	edited.Lines[0].UnitPriceMinor = 1071
	other := legacyFromOrder(items, false)
	other.Currency = "USD"

	cases := []struct {
		name          string
		inv           invoices.Invoice
		filed, locked bool
		action        invoices.RepairAction
		skip          invoices.RepairSkip
	}{
		{"not sent, open period: corrected in place", open, false, false, invoices.RepairInPlace, ""},
		{"sent: credited and issued again", sent, false, false, invoices.RepairReissue, ""},
		{"in a filed period: credited and issued again", open, true, false, invoices.RepairReissue, ""},
		{"a payment in a filed period cannot move", sent, false, true, invoices.RepairNone, invoices.SkipPaymentLocked},
		{"credited already", credited, false, false, invoices.RepairNone, invoices.SkipCredited},
		{"edited by hand", edited, false, false, invoices.RepairNone, invoices.SkipEditedByHand},
		{"another currency", other, false, false, invoices.RepairNone, invoices.SkipCurrency},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, skip := invoices.PlanRepair(tc.inv, "EUR", total, items, tc.filed, tc.locked)
			assert.Equal(t, tc.action, action)
			assert.Equal(t, tc.skip, skip)
		})
	}
	match := legacyFromOrder(items, false)
	action, skip := invoices.PlanRepair(match, "EUR", match.Totals().Gross, items, false, false)
	assert.Equal(t, invoices.RepairNone, action, "nothing to repair when the totals agree")
	assert.Empty(t, skip)
	assert.Equal(t, invoices.RepairReason(""), invoices.RepairReasonOf(match, match.Totals().Gross, items))
	assert.Equal(t, invoices.ReasonTotal, invoices.RepairReasonOf(open, total, items))
}

// €0.05 at 9% booked under sales_zero: the VAT rounds to €0.00 either
// way, so the total agrees with the order, but the line is in the wrong
// VAT box. The order line's code tells: it is repaired too (#177).
func TestPlanRepair_aWrongVATCodeWithTheRightTotal(t *testing.T) {
	low, zero := "sales_low", "sales_zero"
	items := []oms.SalesOrderLineItem{{Name: "Sample", Quantity: 1, TotalMinorUnits: 5, TotalTaxMinorUnits: 0, VATCodeID: &low}}
	inv := legacyFromOrder(items, false)
	inv.Lines[0].VATCodeID, inv.Lines[0].VATRateBasisPoints = &zero, 0
	require.Equal(t, int64(5), inv.Totals().Gross)

	assert.Equal(t, invoices.ReasonVATCode, invoices.RepairReasonOf(inv, 5, items))
	action, skip := invoices.PlanRepair(inv, "EUR", 5, items, false, false)
	assert.Equal(t, invoices.RepairInPlace, action)
	assert.Empty(t, skip)
	sentAt := day
	inv.SentAt = &sentAt
	action, _ = invoices.PlanRepair(inv, "EUR", 5, items, false, false)
	assert.Equal(t, invoices.RepairReissue, action, "sent: credited and issued again, as for a wrong total")

	right := legacyFromOrder(items, false)
	right.Lines[0].VATCodeID = &low
	assert.Equal(t, invoices.RepairReason(""), invoices.RepairReasonOf(right, 5, items), "the order's code: nothing to repair")
	noCode := []oms.SalesOrderLineItem{{Name: "Sample", Quantity: 1, TotalMinorUnits: 5}}
	assert.Equal(t, invoices.RepairReason(""), invoices.RepairReasonOf(inv, 5, noCode), "an order line without a code says nothing")
}

func TestUnfoldedDescription(t *testing.T) {
	assert.Equal(t, "Product E", invoices.UnfoldedDescription("5 × Product E", "Product E", 5))
	assert.Equal(t, "Reworded", invoices.UnfoldedDescription("Reworded", "Product E", 5))
	assert.Equal(t, "Shipping", invoices.UnfoldedDescription("Shipping", "", 1))
}

// copiedFrom is an invoice made from items as CommerceOS makes it since
// #116: each line copied as charged.
func copiedFrom(items []oms.SalesOrderLineItem) invoices.Invoice {
	inv := issued()
	inv.Lines = nil
	for _, li := range items {
		l := line(li.Name, li.Quantity*1000, 0, 900)
		l.SetCopied(li.TotalExclTax(), li.TotalTaxMinorUnits, false)
		inv.Lines = append(inv.Lines, l)
	}
	return inv
}

// The issue's example (#295): Product B refunded before invoicing.
func refundedOrder() ([]oms.SalesOrderLineItem, int64) {
	return []oms.SalesOrderLineItem{
		{Name: "Product A", Quantity: 2, TotalMinorUnits: 2000, TotalTaxMinorUnits: 180},
		{Name: "Product B", Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45, RefundedQuantity: 1, RefundedAmountMinorUnits: 545},
		{Name: "Shipping", Kind: oms.LineKindShipping, Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45},
	}, 3270
}

func TestRepairReasonOf_aNetInvoiceOfARefundedOrderIsRight(t *testing.T) {
	items, total := refundedOrder()
	net := copiedFrom(oms.InvoicedLines(items))
	require.Equal(t, int64(2725), net.Totals().Gross)
	assert.Equal(t, invoices.RepairReason(""), invoices.RepairReasonOf(net, total, items))
	action, skip := invoices.PlanRepair(net, "EUR", total, items, false, false)
	assert.Equal(t, invoices.RepairNone, action)
	assert.Equal(t, invoices.RepairSkip(""), skip)
}

// Issued before the refund, the invoice charges the whole order: that is
// the credit note's to put right, not a total to repair.
func TestRepairReasonOf_anInvoiceOfTheWholeOrderBeforeItsRefundIsNotRepaired(t *testing.T) {
	items, total := refundedOrder()
	full := copiedFrom(items)
	require.Equal(t, total, full.Totals().Gross)
	assert.Equal(t, invoices.RepairReason(""), invoices.RepairReasonOf(full, total, items))
}

func TestRepairReasonOf_aNetInvoiceACentOffIsRepairedToTheNetTotal(t *testing.T) {
	items, total := repairOrder()
	items = append(items, oms.SalesOrderLineItem{Name: "Product G", Quantity: 1, TotalMinorUnits: 300, TotalTaxMinorUnits: 27,
		RefundedQuantity: 1, RefundedAmountMinorUnits: 327})
	total += 327
	legacy := legacyFromOrder(oms.InvoicedLines(items), false)
	assert.Equal(t, invoices.ReasonTotal, invoices.RepairReasonOf(legacy, total, items))
	basis, lines := invoices.OrderBasis(legacy, total, items)
	assert.Equal(t, total-327, basis)
	assert.Len(t, lines, 3)
	action, _ := invoices.PlanRepair(legacy, "EUR", total, items, false, false)
	assert.Equal(t, invoices.RepairInPlace, action, "its lines are the net order lines, its VAT a cent off")
}

// Orders without refunds are judged as before.
func TestOrderBasis_withoutRefundsIsTheOrder(t *testing.T) {
	items, total := repairOrder()
	basis, lines := invoices.OrderBasis(legacyFromOrder(items, false), total, items)
	assert.Equal(t, total, basis)
	assert.Equal(t, items, lines)
}

// Two refunds (#295): Product B before the invoice, one Product A after
// it, credited by a credit note. The invoice is net of the first only and
// agrees with its order once the second is taken as the credit note's.
func TestOrderInvoice_aRefundAfterIssueIsTheCreditNotes(t *testing.T) {
	items, total := refundedOrder()
	net := copiedFrom(oms.InvoicedLines(items))
	a := "a"
	items[0].ID = a
	items[0].RefundedQuantity, items[0].RefundedAmountMinorUnits = 1, 1090
	oi := invoices.OrderInvoice{Invoice: net, OrderTotalMinor: total, OrderLines: items,
		RefundsAfterIssue: oms.SalesOrderRefunds{{LineItemID: &a, Quantity: 1, AmountMinorUnits: 1090, AfterInvoiceIssued: true}}}

	assert.Equal(t, invoices.ReasonTotal, invoices.RepairReasonOf(net, total, items), "judged by every refund, it looks wrong")
	assert.Equal(t, invoices.RepairReason(""), invoices.RepairReasonOf(net, total, oi.Lines()))
	assert.Equal(t, int64(2), oi.Lines()[0].Quantity)
	assert.Zero(t, oi.Lines()[0].RefundedQuantity)
	assert.Equal(t, int64(1), items[0].RefundedQuantity, "the order's lines stay as they are")
}
