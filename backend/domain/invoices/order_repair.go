package invoices

import (
	"fmt"

	"github.com/adirkuhn/commerceos/domain/oms"
)

// Invoices made from a sales order before issue #116 worked the order out
// again (VAT rounded once per rate) instead of copying it, so some came
// to a cent or two more or less than the order. The repair finds them
// and brings each to its order's total, the way the books allow.

// RepairAction is what the repair does to an invoice whose total is not
// its order's.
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
	case inv.Totals().Gross == orderTotal:
		return RepairNone, ""
	case len(inv.CreditNotes) > 0:
		return RepairNone, SkipCredited
	case inv.Currency != orderCurrency:
		return RepairNone, SkipCurrency
	case !MadeFromOrderLines(inv, items):
		return RepairNone, SkipEditedByHand
	case inv.SentAt == nil && !filed:
		return RepairInPlace, ""
	case paymentLocked:
		return RepairNone, SkipPaymentLocked
	}
	return RepairReissue, ""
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
}
