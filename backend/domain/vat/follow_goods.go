package vat

// GoodsNet is what an order's goods line comes to without VAT, and the
// code it is taxed under ("" when it has none).
type GoodsNet struct {
	CodeID string
	Net    int64
}

// Share is the part of a charge taxed under CodeID ("" when the goods
// have no code, or there are no goods to follow).
type Share struct {
	CodeID string
	Amount int64
}

// FollowGoods splits a charge with no rate of its own (shipping or a fee
// the channel did not tax) over the VAT codes of the goods it goes with,
// in proportion to the goods' net per code: an order of only 9% goods
// ships at 9%, a mixed one partly at each rate. The cents rounding leaves
// over go to the largest share. Codes come in the order they first
// appear; codes whose goods come to nothing (or less) take no part. With
// no goods to follow the whole charge is one share without a code. A zero
// amount has no shares.
func FollowGoods(goods []GoodsNet, amount int64) []Share {
	if amount == 0 {
		return nil
	}
	var shares []Share
	nets := map[string]int64{}
	for _, g := range goods {
		if _, seen := nets[g.CodeID]; !seen {
			shares = append(shares, Share{CodeID: g.CodeID})
		}
		nets[g.CodeID] += g.Net
	}
	kept := shares[:0]
	var total int64
	for _, s := range shares {
		if nets[s.CodeID] > 0 {
			kept = append(kept, s)
			total += nets[s.CodeID]
		}
	}
	if total == 0 {
		return []Share{{Amount: amount}}
	}
	sign := int64(1)
	if amount < 0 {
		sign, amount = -1, -amount
	}
	var given int64
	largest := 0
	for i := range kept {
		kept[i].Amount = amount * nets[kept[i].CodeID] / total
		given += kept[i].Amount
		if kept[i].Amount > kept[largest].Amount {
			largest = i
		}
	}
	kept[largest].Amount += amount - given
	for i := range kept {
		kept[i].Amount *= sign
	}
	return kept
}
