package oms

// ItemsChangeKind is which customer message fits an order's changes
// (#297 part 2): refunded items, replaced items, or both. Extra items alone
// never ask for a message.
type ItemsChangeKind string

const (
	ItemsChangeNone        ItemsChangeKind = ""
	ItemsChangeRefund      ItemsChangeKind = "refund"
	ItemsChangeReplacement ItemsChangeKind = "replacement"
	ItemsChangeBoth        ItemsChangeKind = "both"
)

// RefundedItem is one order line given back in part or whole: every
// refund change of the line together.
type RefundedItem struct {
	LineItemID       string
	Name             string
	Quantity         int64
	AmountMinorUnits int64
	// Reason is staff's internal note ("no stock"); the customer sees it
	// only when a template uses it.
	Reason string
}

// ReplacedItem is part of an order line given as another product: one
// substitute change.
type ReplacedItem struct {
	LineItemID       string
	OriginalName     string
	OriginalQuantity int64
	NewSKUID         string
	NewName          string
	NewQuantity      int64
}

// ExtraItem is an item added to the order, free or charged.
type ExtraItem struct {
	Name     string
	Quantity int64
	Free     bool
}

// ItemsChanged is what a fulfilment step really changed in an order, as
// the customer is told it.
type ItemsChanged struct {
	Refunded []RefundedItem
	Replaced []ReplacedItem
	Extras   []ExtraItem
}

// Kind is the message that fits: none without refunds or replacements.
func (c ItemsChanged) Kind() ItemsChangeKind {
	switch {
	case len(c.Refunded) > 0 && len(c.Replaced) > 0:
		return ItemsChangeBoth
	case len(c.Refunded) > 0:
		return ItemsChangeRefund
	case len(c.Replaced) > 0:
		return ItemsChangeReplacement
	}
	return ItemsChangeNone
}

// RefundTotal is the money every refunded item gives back, VAT included.
func (c ItemsChanged) RefundTotal() int64 {
	var total int64
	for _, r := range c.Refunded {
		total += r.AmountMinorUnits
	}
	return total
}

// SKUNamer names a SKU for the customer ("" when it is unknown).
type SKUNamer func(skuID string) string

// SummarizeItemsChanged is what changes do to the order's lines, for the
// customer: refunds per line, each replacement, and the extra items.
// A substitute or extra item shipped without (ShippedWithout, or
// shippedWithout says so -- staff's decision for this finish) changed
// nothing and is left out: a replacement that never went in the box is no
// replacement. Changes on a line not on the order are skipped.
func SummarizeItemsChanged(changes []StagedChange, lines []SalesOrderLineItem, shippedWithout func(changeID string) bool, name SKUNamer) ItemsChanged {
	byID := make(map[string]SalesOrderLineItem, len(lines))
	for _, l := range lines {
		byID[l.ID] = l
	}
	without := func(c StagedChange) bool {
		return c.ShippedWithout || (shippedWithout != nil && shippedWithout(c.ID))
	}
	skuName := func(id string) string {
		if name == nil {
			return ""
		}
		return name(id)
	}

	var out ItemsChanged
	refundAt := map[string]int{}
	for _, c := range changes {
		switch c.Action {
		case ChangeRefund:
			li, ok := lineOf(c, byID)
			if !ok {
				continue
			}
			if i, seen := refundAt[li.ID]; seen {
				out.Refunded[i].Quantity += c.Quantity
				out.Refunded[i].AmountMinorUnits += li.RefundAmount(c.Quantity)
				if out.Refunded[i].Reason == "" {
					out.Refunded[i].Reason = c.Reason
				}
				continue
			}
			refundAt[li.ID] = len(out.Refunded)
			out.Refunded = append(out.Refunded, RefundedItem{
				LineItemID: li.ID, Name: li.Name, Quantity: c.Quantity, AmountMinorUnits: li.RefundAmount(c.Quantity), Reason: c.Reason,
			})
		case ChangeSubstitute:
			li, ok := lineOf(c, byID)
			if !ok || without(c) {
				continue
			}
			covered := c.Quantity
			if c.OriginalQtyCovered != nil {
				covered = *c.OriginalQtyCovered
			}
			newName := skuName(c.SKUID)
			if newName == "" {
				newName = c.SKUID
			}
			out.Replaced = append(out.Replaced, ReplacedItem{
				LineItemID: li.ID, OriginalName: li.Name, OriginalQuantity: covered, NewSKUID: c.SKUID, NewName: newName, NewQuantity: c.Quantity,
			})
		case ChangeFreebie, ChangeNewItem:
			if without(c) {
				continue
			}
			n := c.Reason
			if n == "" {
				n = skuName(c.SKUID)
			}
			out.Extras = append(out.Extras, ExtraItem{Name: n, Quantity: c.Quantity, Free: c.Action == ChangeFreebie})
		}
	}
	return out
}

func lineOf(c StagedChange, byID map[string]SalesOrderLineItem) (SalesOrderLineItem, bool) {
	if c.LineItemID == nil {
		return SalesOrderLineItem{}, false
	}
	li, ok := byID[*c.LineItemID]
	return li, ok
}
