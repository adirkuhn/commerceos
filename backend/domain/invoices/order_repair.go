package invoices

import (
	"fmt"

	"github.com/adirkuhn/commerceos/domain/oms"
)

// Invoices made from a sales order before issue #116 worked the order out
// again (VAT rounded once per rate, the VAT code from the rate the
// amounts showed) instead of copying it, so some came to a cent or two
// more or less than the order, and some put a line under another VAT
// code than the order's (EUR 0.05 at 9% shows no VAT: booked as 0%, the
// total right all the same, #177). The repair finds them and brings each
// to its order's total and codes, the way the books allow.

// RepairReason is why an invoice is up for repair.
type RepairReason string

const (
	// ReasonTotal: its total is not its order's.
	ReasonTotal RepairReason = "total"
	// ReasonVATCode: its total is its order's, but a line is under
	// another VAT code than the order line it was made from.
	ReasonVATCode RepairReason = "vat_code"
)

// RepairReasonOf is why inv, made from an order of orderTotal with lines
// items, is up for repair; "" when it agrees with its order -- as
// invoiced net of its refunds, or, issued before them, as a whole
// (OrderBasis).
func RepairReasonOf(inv Invoice, orderTotal int64, items []oms.SalesOrderLineItem) RepairReason {
	total, lines := OrderBasis(inv, orderTotal, items)
	switch {
	case inv.Totals().Gross != total:
		return ReasonTotal
	case LineCodesDiffer(inv, lines):
		return ReasonVATCode
	}
	return ""
}

// OrderBasis is what inv, made from an order of orderTotal with lines
// items, is to come to and the order lines it was made from: the order
// net of its refunds (oms.InvoicedLines, #295), unless inv charges the
// whole order -- issued before the refund, it is the credit note's to put
// right, not the repair's. An order never refunded is itself.
func OrderBasis(inv Invoice, orderTotal int64, items []oms.SalesOrderLineItem) (int64, []oms.SalesOrderLineItem) {
	refunded := oms.RefundedMinorUnits(items)
	if refunded == 0 || inv.Totals().Gross == orderTotal {
		return orderTotal, items
	}
	return orderTotal - refunded, oms.InvoicedLines(items)
}

// LineCodesDiffer says whether a line of inv is under another VAT code
// than the order line it was made from (one per order line, in order). An
// order line without a code says nothing: the copy keeps the invoice's.
func LineCodesDiffer(inv Invoice, items []oms.SalesOrderLineItem) bool {
	if len(inv.Lines) != len(items) {
		return false
	}
	for i, li := range items {
		if li.VATCodeID == nil {
			continue
		}
		if l := inv.Lines[i]; l.VATCodeID == nil || *l.VATCodeID != *li.VATCodeID {
			return true
		}
	}
	return false
}

// RepairAction is what the repair does to an invoice whose total (or a
// line's VAT code) is not its order's.
type RepairAction string

const (
	// RepairNone: nothing (it agrees with its order, or is skipped).
	RepairNone RepairAction = ""
	// RepairInPlace: never sent and in an open period, its lines take
	// the order's amounts as charged; its entry is posted again.
	RepairInPlace RepairAction = "correct_in_place"
	// RepairReissue: sent, or booked in a filed period, it stays as it
	// is; a credit note cancels it, a new invoice copied from the order
	// replaces it and takes its payments.
	RepairReissue RepairAction = "credit_and_reissue"
)

// RepairSkip is why an invoice whose total is not its order's is left
// alone.
type RepairSkip string

const (
	// SkipEditedByHand: its lines are not the ones made from the order's
	// (an amount changed, a line added or removed): it says what the shop
	// meant it to say.
	SkipEditedByHand RepairSkip = "edited_by_hand"
	// SkipCredited: it has a credit note already; the shop is on it.
	SkipCredited RepairSkip = "credited"
	// SkipCurrency: invoiced in another currency than the order's.
	SkipCurrency RepairSkip = "currency"
	// SkipPaymentLocked: it would be issued again, but a payment of it is
	// booked in a closed year or filed VAT period and cannot move.
	SkipPaymentLocked RepairSkip = "payment_locked"
)

// MadeFromOrderLines says whether inv's lines are the ones made from the
// order's lines before issue #116, unchanged: one per order line, in
// order, none copied, each of the order line's total (with VAT when the
// invoice's prices include it). Wording may differ.
func MadeFromOrderLines(inv Invoice, items []oms.SalesOrderLineItem) bool {
	if len(inv.Lines) != len(items) {
		return false
	}
	for i, l := range inv.Lines {
		want := items[i].TotalExclTax()
		if inv.PricesIncludeTax {
			want = items[i].TotalInclTax()
		}
		if l.Copied() || l.Amount() != want {
			return false
		}
	}
	return true
}

// PlanRepair decides what the repair does to inv, an issued invoice made
// from an order of orderTotal in orderCurrency with lines items. filed:
// inv is booked in a closed year or filed VAT period; paymentLocked: so
// is one of its payments.
func PlanRepair(inv Invoice, orderCurrency string, orderTotal int64, items []oms.SalesOrderLineItem, filed, paymentLocked bool) (RepairAction, RepairSkip) {
	switch {
	case RepairReasonOf(inv, orderTotal, items) == "":
		return RepairNone, ""
	case len(inv.CreditNotes) > 0:
		return RepairNone, SkipCredited
	case inv.Currency != orderCurrency:
		return RepairNone, SkipCurrency
	case !MadeFromOrderLines(inv, basisLines(inv, orderTotal, items)):
		return RepairNone, SkipEditedByHand
	case inv.SentAt == nil && !filed:
		return RepairInPlace, ""
	case paymentLocked:
		return RepairNone, SkipPaymentLocked
	}
	return RepairReissue, ""
}

func basisLines(inv Invoice, orderTotal int64, items []oms.SalesOrderLineItem) []oms.SalesOrderLineItem {
	_, lines := OrderBasis(inv, orderTotal, items)
	return lines
}

// UnfoldedDescription is a line's description without the quantity the
// old copy folded into it ("5 × Product E" for 5 of name): name then;
// any other wording stays.
func UnfoldedDescription(description, name string, quantity int64) string {
	if quantity > 1 && description == fmt.Sprintf("%d × %s", quantity, name) {
		return name
	}
	return description
}

// OrderInvoice is an issued invoice made here from a sales order, with
// what the order came to.
type OrderInvoice struct {
	Invoice         Invoice
	OrderNumber     string
	OrderCurrency   string
	OrderTotalMinor int64
	// OrderLines are the order's lines: its goods, then its charges, each
	// in the order they were made (as the invoice was made from them).
	OrderLines []oms.SalesOrderLineItem
	// RefundsAfterIssue are the order's refunds recorded after the
	// invoice was issued (#295): a credit note's, not in its lines.
	RefundsAfterIssue oms.SalesOrderRefunds
}

// Lines are the order's lines as the invoice was made from them: without
// the refunds recorded after it was issued, so an invoice made net of an
// earlier refund and credited for a later one agrees with its order.
func (oi OrderInvoice) Lines() []oms.SalesOrderLineItem {
	return oms.WithoutRefunds(oi.OrderLines, oi.RefundsAfterIssue)
}
