package oms

// An order is invoiced net of what was refunded of it before the invoice
// (#295): a fully refunded line is left out, a partly refunded one keeps
// the units left and its amounts less the refunded share. The invoice then
// comes to the order's total less the refunded amount, to the cent.

// FullyRefunded reports a line every unit of which was refunded.
func (li SalesOrderLineItem) FullyRefunded() bool {
	return li.Quantity > 0 && li.RefundedQuantity >= li.Quantity
}

// RefundedShare is the part of the line's gross (VAT included) and of its
// VAT the refunds took off. A fully refunded line gives all of it back; a
// partly refunded one its refunded amount, never more than the line
// charged (refunds recorded before RefundAmount were price x quantity).
// The VAT share is the line's VAT in proportion to the gross refunded,
// rounded once, so gross less the share is always a whole line again.
func (li SalesOrderLineItem) RefundedShare() (gross, vat int64) {
	total := li.TotalInclTax()
	switch {
	case li.RefundedQuantity <= 0 && li.RefundedAmountMinorUnits <= 0:
		return 0, 0
	case li.FullyRefunded():
		return total, li.TotalTaxMinorUnits
	}
	gross = min(max(li.RefundedAmountMinorUnits, 0), total)
	if total <= 0 {
		return 0, 0
	}
	return gross, roundDiv(li.TotalTaxMinorUnits*gross, total)
}

// NetOfRefunds is the line as it is invoiced: the units not refunded, and
// its total and VAT less the refunded share (RefundedShare), stored the
// way the line stores its own (TotalIncludesTax). It carries no refund of
// its own any more. A line never refunded is returned as it is.
func (li SalesOrderLineItem) NetOfRefunds() SalesOrderLineItem {
	if li.RefundedQuantity <= 0 && li.RefundedAmountMinorUnits <= 0 {
		return li
	}
	gross, vat := li.RefundedShare()
	out := li
	out.Quantity = max(li.Quantity-li.RefundedQuantity, 0)
	out.TotalTaxMinorUnits = li.TotalTaxMinorUnits - vat
	if li.TotalIncludesTax {
		out.TotalMinorUnits = li.TotalMinorUnits - gross
	} else {
		out.TotalMinorUnits = li.TotalMinorUnits - (gross - vat)
	}
	out.RefundedQuantity, out.RefundedAmountMinorUnits = 0, 0
	return out
}

// InvoicedLines are the order's lines as invoiced (NetOfRefunds), in
// order, fully refunded ones left out.
func InvoicedLines(items []SalesOrderLineItem) []SalesOrderLineItem {
	out := make([]SalesOrderLineItem, 0, len(items))
	for _, li := range items {
		if li.FullyRefunded() {
			continue
		}
		out = append(out, li.NetOfRefunds())
	}
	return out
}

// RefundedMinorUnits is what the order's invoice leaves out for refunds:
// the gross refunded share of each line (RefundedShare).
func RefundedMinorUnits(items []SalesOrderLineItem) int64 {
	var sum int64
	for _, li := range items {
		gross, _ := li.RefundedShare()
		sum += gross
	}
	return sum
}

// EveryGoodsLineRefunded reports an order whose goods were all refunded:
// nothing was sold, so it gets no invoice. Its shipping and fees alone are
// no sale. An order without goods lines says false.
func EveryGoodsLineRefunded(items []SalesOrderLineItem) bool {
	goods := 0
	for _, li := range items {
		if li.IsCharge() {
			continue
		}
		goods++
		if !li.FullyRefunded() {
			return false
		}
	}
	return goods > 0
}
