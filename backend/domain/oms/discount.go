package oms

// SpreadDiscount splits an order-level discount (a coupon, a discount
// given at the till) over the order's lines in proportion to their
// amounts, the way WooCommerce does, so each line's VAT is worked out on
// what was actually paid for it. The cents rounding leaves over go to the
// largest line; a line without a positive amount takes none, and no line
// is discounted below zero.
func SpreadDiscount(amounts []int64, discount int64) []int64 {
	shares := make([]int64, len(amounts))
	var total int64
	for _, a := range amounts {
		if a > 0 {
			total += a
		}
	}
	if discount <= 0 || total == 0 {
		return shares
	}
	if discount >= total {
		for i, a := range amounts {
			shares[i] = max(a, 0)
		}
		return shares
	}
	var given int64
	largest := -1
	for i, a := range amounts {
		if a <= 0 {
			continue
		}
		shares[i] = discount * a / total
		given += shares[i]
		if largest < 0 || a > amounts[largest] {
			largest = i
		}
	}
	shares[largest] += discount - given
	return shares
}

// DiscountLine takes a line's share of the order's discount off its
// total, then works its VAT out again on what is left: at rate (basis
// points, VAT included in the amount or on top as inclusive says), or,
// when the rate is not known (rate < 0), in proportion to what the VAT
// was. The subtotal keeps the price before discount.
func DiscountLine(l LineAmounts, share, rate int64, inclusive bool) LineAmounts {
	if share == 0 {
		return l
	}
	total := l.Total - share
	var tax int64
	switch {
	case rate >= 0:
		tax = PriceLine(1, total, rate, inclusive).TotalTax
	case l.Total != 0:
		tax = roundDiv(l.TotalTax*total, l.Total)
	}
	l.Total, l.TotalTax = total, tax
	return l
}
