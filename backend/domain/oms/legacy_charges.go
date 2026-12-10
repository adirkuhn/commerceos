package oms

// LegacyCharge is shipping or a fee an order kept only in its old
// shipping/fee columns, read back for a charge line (see LegacyChargesOf).
type LegacyCharge struct {
	Kind LineKind
	Name string
	// Amount is the column's amount, which the order's total holds.
	Amount int64
	// Tax is the part of the order's VAT left over after its goods that
	// this charge carried; Inclusive says whether Amount holds it.
	Tax       int64
	Inclusive bool
	// AtGoodsVAT: no VAT was charged on it while the goods had VAT -- it
	// is to follow the goods' VAT out of Amount (Amount stays the gross).
	AtGoodsVAT bool
}

// LegacyChargesOf are an order's shipping and fee from its old columns:
// the VAT the order has beyond its goods' is theirs, split in proportion
// to their amounts, the last taking the remainder, in the goods' price
// mode. When that is nothing yet the goods had VAT, they were charged at
// 0% and are marked AtGoodsVAT.
func LegacyChargesOf(o SalesOrder, goods []SalesOrderLineItem) []LegacyCharge {
	var out []LegacyCharge
	if o.ShippingTotalMinorUnits != 0 {
		out = append(out, LegacyCharge{Kind: LineKindShipping, Name: o.ShippingMethodTitle, Amount: o.ShippingTotalMinorUnits})
	}
	if o.FeeTotalMinorUnits != 0 {
		out = append(out, LegacyCharge{Kind: LineKindFee, Name: o.FeeLabel, Amount: o.FeeTotalMinorUnits})
	}
	if len(out) == 0 {
		return nil
	}
	inclusive := len(goods) > 0 && goods[0].TotalIncludesTax
	var goodsTax int64
	for _, g := range goods {
		goodsTax += g.TotalTaxMinorUnits
	}
	left := o.TaxTotalMinorUnits - goodsTax
	if left == 0 && goodsTax != 0 {
		for i := range out {
			out[i].Inclusive, out[i].AtGoodsVAT = true, true
		}
		return out
	}
	var sum int64
	for _, c := range out {
		sum += abs64(c.Amount)
	}
	given := int64(0)
	for i := range out {
		out[i].Inclusive = inclusive
		if i == len(out)-1 {
			out[i].Tax = left - given
			break
		}
		out[i].Tax = left * abs64(out[i].Amount) / sum
		given += out[i].Tax
	}
	return out
}

// UnlinedFee is what an order's total holds beyond its goods, its VAT and
// its shipping: the fees of a channel order whose fees were never kept.
func UnlinedFee(o SalesOrder, goods []SalesOrderLineItem) int64 {
	fee := o.TotalMinorUnits - o.TaxTotalMinorUnits - o.ShippingTotalMinorUnits
	for _, g := range goods {
		fee -= g.TotalExclTax()
	}
	return fee
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
