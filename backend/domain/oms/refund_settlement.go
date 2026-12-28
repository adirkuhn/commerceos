package oms

import "sort"

// RefundShare is one refund change in money (#335): the value of the
// items it gives back (GoodsMinor, what the invoice or credit note
// credits) and what is paid back for it (PayMinor, what its route and the
// invoice's negative payment take) once the items added with a price
// are taken off. Both include VAT.
type RefundShare struct {
	GoodsMinor int64
	PayMinor   int64
}

// Settlement is what one packing (or picking) session's changes come to
// in money: the items refunded, less the items added with a price, is
// what the customer is paid back -- or, when the added items cost more,
// what they still owe (nothing is charged automatically). Free items and
// items shipped without count nothing.
type Settlement struct {
	RefundedMinor  int64
	AddedMinor     int64
	ToPayBackMinor int64
	OwedMinor      int64
	// PerRefund is each refund change's share, by change id; the pay
	// shares add up to ToPayBackMinor to the cent.
	PerRefund map[string]RefundShare
}

// AddedAmount is an item added with a price, VAT included, as the order
// line it becomes is priced.
type AddedAmount func(c StagedChange) int64

// Settle settles a session's changes -- all of them, those an earlier
// finish attempt already applied too, so a retry gives every refund the
// same share and nothing is taken off twice. shippedWithout is staff's
// choice for this finish (nil: none); a change's own ShippedWithout says
// an earlier one. A refund of a line not on the order is skipped.
//
// The added amount is divided over the refunds in proportion to their
// value, the cents left over by the largest remainders (ties to the
// earliest change), in scan order whatever order the changes come in.
func Settle(changes []StagedChange, lines []SalesOrderLineItem, shippedWithout func(changeID string) bool, added AddedAmount) Settlement {
	byID := make(map[string]SalesOrderLineItem, len(lines))
	for _, l := range lines {
		byID[l.ID] = l
	}
	ordered := append([]StagedChange(nil), changes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if !ordered[i].ScannedAt.Equal(ordered[j].ScannedAt) {
			return ordered[i].ScannedAt.Before(ordered[j].ScannedAt)
		}
		return ordered[i].ID < ordered[j].ID
	})

	out := Settlement{PerRefund: map[string]RefundShare{}}
	var refunds []string
	for _, c := range ordered {
		switch c.Action {
		case ChangeRefund:
			li, ok := lineOf(c, byID)
			if !ok {
				continue
			}
			goods := li.RefundAmount(c.Quantity)
			out.RefundedMinor += goods
			out.PerRefund[c.ID] = RefundShare{GoodsMinor: goods, PayMinor: goods}
			refunds = append(refunds, c.ID)
		case ChangeNewItem:
			if c.ShippedWithout || (shippedWithout != nil && shippedWithout(c.ID)) {
				continue
			}
			out.AddedMinor += added(c)
		}
	}

	off := min(out.AddedMinor, out.RefundedMinor)
	out.ToPayBackMinor = out.RefundedMinor - off
	out.OwedMinor = out.AddedMinor - off
	if off == 0 || out.RefundedMinor == 0 {
		return out
	}
	// Largest remainder: each refund takes floor(off × goods / refunded),
	// the cents still left go to the largest remainders.
	type part struct {
		id        string
		take, rem int64
	}
	parts := make([]part, len(refunds))
	var taken int64
	for i, id := range refunds {
		g := out.PerRefund[id].GoodsMinor
		parts[i] = part{id: id, take: off * g / out.RefundedMinor, rem: off * g % out.RefundedMinor}
		taken += parts[i].take
	}
	byRem := make([]int, len(parts))
	for i := range byRem {
		byRem[i] = i
	}
	sort.SliceStable(byRem, func(a, b int) bool { return parts[byRem[a]].rem > parts[byRem[b]].rem })
	for k := 0; taken < off; k++ {
		parts[byRem[k%len(byRem)]].take++
		taken++
	}
	for _, p := range parts {
		sh := out.PerRefund[p.id]
		sh.PayMinor -= p.take
		out.PerRefund[p.id] = sh
	}
	return out
}
