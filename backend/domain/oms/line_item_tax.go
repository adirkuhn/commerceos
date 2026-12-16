package oms

// TotalExclTax is the line's total without VAT, whichever way it was stored
// (see TotalIncludesTax).
func (li SalesOrderLineItem) TotalExclTax() int64 {
	if li.TotalIncludesTax {
		return li.TotalMinorUnits - li.TotalTaxMinorUnits
	}
	return li.TotalMinorUnits
}

// TotalInclTax is the line's total with VAT -- what the customer paid for it.
func (li SalesOrderLineItem) TotalInclTax() int64 {
	return li.TotalExclTax() + li.TotalTaxMinorUnits
}

// RefundAmount is what refunding quantity units of the line gives back: their
// share of the total the customer paid, VAT included.
func (li SalesOrderLineItem) RefundAmount(quantity int64) int64 {
	if li.Quantity <= 0 {
		return 0
	}
	return roundDiv(li.TotalInclTax()*quantity, li.Quantity)
}

// IncludeTaxAt takes VAT at rate (basis points) out of a line whose total
// includes VAT but carried none: what was paid stays, part of it becomes
// the VAT.
func (li *SalesOrderLineItem) IncludeTaxAt(rate int64) {
	li.SubtotalTaxMinorUnits = PriceCharge(li.SubtotalMinorUnits, rate, true).TotalTax
	li.TotalTaxMinorUnits = PriceCharge(li.TotalMinorUnits, rate, true).TotalTax
}
