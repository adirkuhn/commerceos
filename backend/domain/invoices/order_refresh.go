package invoices

// A draft made from a sales order follows the order's refunds (#295): a
// refund recorded while it is a draft takes the refunded units off its
// lines, unless the shop edited those lines; then the draft is marked for
// review instead (RefundReview) and stays as typed.

// LinesChanged says whether next, a draft's lines as saved again, differ
// from saved, as they were: a line added or removed, or one reworded,
// moved to another product, category or VAT code, or with an amount typed
// in (no longer copied as charged, see KeepCopied).
func LinesChanged(saved, next []Line) bool {
	if len(saved) != len(next) {
		return true
	}
	for i, a := range saved {
		b := next[i]
		switch {
		case a.Description != b.Description, a.QuantityMilli != b.QuantityMilli, a.UnitPriceMinor != b.UnitPriceMinor,
			a.Copied() != b.Copied(), !sameID(a.VATCodeID, b.VATCodeID), !sameID(a.ProductID, b.ProductID),
			!sameID(a.SKUID, b.SKUID), !sameID(a.LedgerAccountID, b.LedgerAccountID):
			return true
		case a.Copied() && (*a.NetMinor != *b.NetMinor || *a.VATMinor != *b.VATMinor):
			return true
		}
	}
	return false
}

// RefreshableFromOrder says whether the draft's lines may be made from its
// order again: a draft of an order, made here, whose lines the shop never
// edited, and never issued (a reopened draft went out with its lines).
func (i Invoice) RefreshableFromOrder() bool {
	return i.Status == Draft && i.SalesOrderID != nil && !i.External && !i.LinesEdited && !i.NumberKept()
}
