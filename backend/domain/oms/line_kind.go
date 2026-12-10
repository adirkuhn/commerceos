package oms

import "strings"

// LineKind is what an order line bills: goods (a product, or a free line
// typed on a manual order) or a charge on the order (shipping, a fee).
// Every line has its own VAT code, charges included, so an order's VAT is
// the sum of its lines'.
type LineKind string

const (
	// LineKindProduct is a product sold, or a channel's item not yet
	// matched to one (SKUID nil): what stock, picking and packing handle.
	LineKindProduct LineKind = "product"
	// LineKindFree is a line typed on a manual order with no product, such
	// as "Installation": billed only, never stocked, picked or matched.
	LineKindFree LineKind = "free"
	// LineKindShipping is what the customer paid for shipping. Quantity 1.
	LineKindShipping LineKind = "shipping"
	// LineKindFee is an extra charge, such as a packaging fee; it may be
	// negative (a channel's discount fee). Quantity 1.
	LineKindFee LineKind = "fee"
)

// IsCharge says whether the kind is a charge on the order rather than
// goods.
func (k LineKind) IsCharge() bool { return k == LineKindShipping || k == LineKindFee }

// KindOrProduct is the line's kind; a line made without one is a product
// line.
func (li SalesOrderLineItem) KindOrProduct() LineKind {
	if li.Kind == "" {
		return LineKindProduct
	}
	return li.Kind
}

// IsFree says whether the line is a free line (LineKindFree).
func (li SalesOrderLineItem) IsFree() bool { return li.Kind == LineKindFree }

// IsCharge says whether the line is shipping or a fee.
func (li SalesOrderLineItem) IsCharge() bool { return li.Kind.IsCharge() }

// SplitLines parts an order's lines into its goods and its charges, each
// in the order given.
func SplitLines(lines []SalesOrderLineItem) (goods, charges []SalesOrderLineItem) {
	for _, l := range lines {
		if l.IsCharge() {
			charges = append(charges, l)
		} else {
			goods = append(goods, l)
		}
	}
	return goods, charges
}

// ChargeTotals is what an order's charge lines come to, each amount as
// its lines hold it (TotalMinorUnits: including VAT for lines priced with
// it, else without) -- the meaning the order's shipping and fee totals
// always had.
type ChargeTotals struct {
	ShippingMinorUnits int64
	// FeeLabel names the fees, their names joined with ", ".
	FeeLabel      string
	FeeMinorUnits int64
}

// ChargeTotalsOf adds up the charge lines among lines.
func ChargeTotalsOf(lines []SalesOrderLineItem) ChargeTotals {
	var t ChargeTotals
	var names []string
	for _, l := range lines {
		switch l.Kind {
		case LineKindShipping:
			t.ShippingMinorUnits += l.TotalMinorUnits
		case LineKindFee:
			t.FeeMinorUnits += l.TotalMinorUnits
			if n := strings.TrimSpace(l.Name); n != "" && !contains(names, n) {
				names = append(names, n)
			}
		}
	}
	t.FeeLabel = strings.Join(names, ", ")
	return t
}

func contains(values []string, v string) bool {
	for _, x := range values {
		if x == v {
			return true
		}
	}
	return false
}

// IsProduct says whether the line is a product line (LineKindProduct):
// one stock, picking and packing deal with.
func (li SalesOrderLineItem) IsProduct() bool { return li.KindOrProduct() == LineKindProduct }
