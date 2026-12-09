package assets

import (
	"slices"
	"time"
)

// RegisterRow is one asset in the register over a period.
type RegisterRow struct {
	Asset Asset
	// CostStart is the cost of the asset if the shop had it when the
	// period began; Additions its cost if bought within the period.
	CostStart, Additions int64
	// AccumulatedStart is what was written off before the period.
	AccumulatedStart int64
	// Depreciation is what the period wrote off.
	Depreciation int64
	// DisposedCost and DisposedAccumulated leave the books when the asset
	// went within the period.
	DisposedCost, DisposedAccumulated int64
	// CostEnd, AccumulatedEnd and BookValueEnd are what stands at the end.
	CostEnd, AccumulatedEnd, BookValueEnd int64
}

// Register is the asset register: every asset the shop had during a
// period with how its cost and depreciation moved. Its end columns add up
// to the balances of the asset and accumulated depreciation accounts
// when every asset's purchase is in the books.
type Register struct {
	From, To time.Time
	Rows     []RegisterRow
	Totals   RegisterRow
}

func (a Asset) disposedBy(t time.Time) bool { return a.DisposedOn != nil && !a.DisposedOn.After(t) }

// NewRegister builds the register of list over from to to, oldest
// purchase first: assets bought after the period or gone before it are
// left out.
func NewRegister(list []Asset, from, to time.Time) Register {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b Asset) int { return a.PurchaseDate.Compare(b.PurchaseDate) })
	from, to = day(from), day(to)
	before := from.AddDate(0, 0, -1)
	out := Register{From: from, To: to}
	for _, a := range list {
		if a.PurchaseDate.After(to) || a.disposedBy(before) {
			continue
		}
		r := RegisterRow{Asset: a}
		if a.PurchaseDate.Before(from) {
			r.CostStart, r.AccumulatedStart = a.Cost, a.Accumulated(before)
		} else {
			r.Additions = a.Cost
		}
		accEnd := a.Accumulated(to)
		r.Depreciation = accEnd - r.AccumulatedStart
		if a.disposedBy(to) {
			r.DisposedCost, r.DisposedAccumulated = a.Cost, accEnd
		} else {
			r.CostEnd, r.AccumulatedEnd = a.Cost, accEnd
		}
		r.BookValueEnd = r.CostEnd - r.AccumulatedEnd
		out.Rows = append(out.Rows, r)
		t := &out.Totals
		t.CostStart += r.CostStart
		t.Additions += r.Additions
		t.AccumulatedStart += r.AccumulatedStart
		t.Depreciation += r.Depreciation
		t.DisposedCost += r.DisposedCost
		t.DisposedAccumulated += r.DisposedAccumulated
		t.CostEnd += r.CostEnd
		t.AccumulatedEnd += r.AccumulatedEnd
		t.BookValueEnd += r.BookValueEnd
	}
	return out
}
