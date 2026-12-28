package owners

import (
	"sort"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrSplitNotWhole = errs.New("OWNERS_SPLIT_NOT_WHOLE", "the partners' shares add up to 100%")
	ErrSplitPartners = errs.New("OWNERS_SPLIT_PARTNERS", "the split names each partner of the year once, and no one else")
	ErrSplitNegative = errs.New("OWNERS_SPLIT_NEGATIVE", "a labour fee, interest or share is not negative")
	ErrSplitMissing  = errs.New("OWNERS_SPLIT_MISSING", "set the year's profit split over the partners before closing it")
	ErrYearClosed    = errs.New("OWNERS_YEAR_CLOSED", "the year is closed: reopen it to change its profit split")
)

const whole = 10000 // 100% in basis points

// Share is what one partner gets of a year's result, in order: a fixed
// labour fee, interest on their capital at the year's start, then a
// percentage of what is left -- profit or loss.
type Share struct {
	PartnerID           string
	LabourFeeMinor      int64
	InterestBasisPoints int
	ShareBasisPoints    int
}

// Split is a financial year's profit split.
type Split struct {
	YearID string
	Shares []Share
}

// Check says whether the split names each of active (the year's partners)
// exactly once, with no negative amounts, and shares adding up to 100%.
func (s Split) Check(active []string) error {
	want := make(map[string]bool, len(active))
	for _, id := range active {
		want[id] = true
	}
	seen := map[string]bool{}
	total := 0
	for _, sh := range s.Shares {
		if !want[sh.PartnerID] || seen[sh.PartnerID] {
			return ErrSplitPartners
		}
		seen[sh.PartnerID] = true
		if sh.LabourFeeMinor < 0 || sh.InterestBasisPoints < 0 || sh.ShareBasisPoints < 0 {
			return ErrSplitNegative
		}
		total += sh.ShareBasisPoints
	}
	if len(seen) != len(want) {
		return ErrSplitPartners
	}
	if total != whole {
		return ErrSplitNotWhole
	}
	return nil
}

// Allocation is one partner's part of a year's result.
type Allocation struct {
	PartnerID      string
	LabourFeeMinor int64
	InterestMinor  int64
	ShareMinor     int64
	TotalMinor     int64
}

// Distribute splits result (profit positive) by the split: the fees and
// the interest on each partner's capital at the year's start (none on a
// negative capital) first, the rest by share to the cent; the allocations
// add up to result exactly. A checked split is assumed.
func (s Split) Distribute(result int64, capitalAtStart map[string]int64) []Allocation {
	out := make([]Allocation, len(s.Shares))
	rest := result
	for i, sh := range s.Shares {
		out[i] = Allocation{PartnerID: sh.PartnerID, LabourFeeMinor: sh.LabourFeeMinor}
		if c := capitalAtStart[sh.PartnerID]; c > 0 {
			out[i].InterestMinor = (c*int64(sh.InterestBasisPoints) + whole/2) / whole
		}
		rest -= out[i].LabourFeeMinor + out[i].InterestMinor
	}
	shares := largestRemainder(rest, s.Shares)
	for i := range out {
		out[i].ShareMinor = shares[i]
		out[i].TotalMinor = out[i].LabourFeeMinor + out[i].InterestMinor + out[i].ShareMinor
	}
	return out
}

// largestRemainder divides amount by the shares' basis points: each the
// floor of its part, the cents left one each to the largest remainders
// (the first on a tie).
func largestRemainder(amount int64, shares []Share) []int64 {
	out := make([]int64, len(shares))
	rem := make([]int64, len(shares))
	left := amount
	for i, sh := range shares {
		exact := amount * int64(sh.ShareBasisPoints)
		out[i] = floorDiv(exact, whole)
		rem[i] = exact - out[i]*whole
		left -= out[i]
	}
	order := make([]int, len(shares))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return rem[order[a]] > rem[order[b]] })
	for k := 0; left > 0 && k < len(order); k++ {
		out[order[k]]++
		left--
	}
	return out
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
