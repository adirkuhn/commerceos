package oms

import (
	"strings"
	"time"

	apptax "github.com/adirkuhn/commerceos/application/tax"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// ChargeLineInput is a charge on an order (shipping, a fee) as its sender
// gives it; it becomes one charge line, or one per VAT code when it
// follows the goods.
type ChargeLineInput struct {
	// Kind is LineKindShipping or LineKindFee.
	Kind omsDomain.LineKind
	// Name is what it is billed under ("PostNL", "Packaging"); "" names it
	// by its kind where it is printed.
	Name string
	// TotalMinorUnits is the charge, VAT included when TotalIncludesTax.
	// A fee may be negative.
	TotalMinorUnits  int64
	TotalIncludesTax bool
	// VATCodeID is the code chosen for it; nil follows the goods (see
	// apptax.OrderCodes.FollowGoods).
	VATCodeID *string
	// TotalTaxMinorUnits is the VAT its sender already worked out (at
	// VATCodeID, else coded by the rate it charges); nil works it out here.
	TotalTaxMinorUnits *int64
	// LedgerAccountID is its category (a revenue account); nil books it
	// to the sales account.
	LedgerAccountID *string
}

// legacyCharges are the charges of a sender that still gives an order's
// shipping and fee as totals: shipping named by its method, the fee by
// its label, priced the way the goods are.
func legacyCharges(shipping int64, shippingName, feeLabel string, fee int64, inclusive bool) []ChargeLineInput {
	var out []ChargeLineInput
	if shipping != 0 {
		out = append(out, ChargeLineInput{Kind: omsDomain.LineKindShipping, Name: shippingName, TotalMinorUnits: shipping, TotalIncludesTax: inclusive})
	}
	if fee != 0 {
		out = append(out, ChargeLineInput{Kind: omsDomain.LineKindFee, Name: feeLabel, TotalMinorUnits: fee, TotalIncludesTax: inclusive})
	}
	return out
}

// goodsIncludeTax says whether an order's goods are priced with VAT in;
// a shop's default when it has none.
func goodsIncludeTax(lines []CreateSalesOrderLineItemInput) bool {
	return len(lines) == 0 || lines[0].TotalIncludesTax
}

// chargeLineItems makes an order's charge lines: each charge at the code
// chosen for it, or split over the goods' codes, its VAT worked out unless
// the sender gave it. A charge of nothing makes no line.
func chargeLineItems(vatCodes *apptax.OrderCodes, tenantID string, goods []omsDomain.SalesOrderLineItem, charges []ChargeLineInput, now time.Time) []omsDomain.SalesOrderLineItem {
	var out []omsDomain.SalesOrderLineItem
	add := func(c ChargeLineInput, code *string, a omsDomain.LineAmounts) {
		out = append(out, omsDomain.SalesOrderLineItem{
			TenantID: tenantID, Kind: c.Kind, Name: strings.TrimSpace(c.Name), Quantity: 1,
			StockStatus:     omsDomain.StockStatusDecremented,
			PriceMinorUnits: a.Total, SubtotalMinorUnits: a.Subtotal, SubtotalTaxMinorUnits: a.SubtotalTax,
			TotalMinorUnits: a.Total, TotalTaxMinorUnits: a.TotalTax, TotalIncludesTax: c.TotalIncludesTax,
			VATCodeID: code, LedgerAccountID: c.LedgerAccountID, CreatedAt: now,
		})
	}
	for _, c := range charges {
		switch {
		case c.TotalMinorUnits == 0 && (c.TotalTaxMinorUnits == nil || *c.TotalTaxMinorUnits == 0):
		case c.TotalTaxMinorUnits != nil:
			a := omsDomain.LineAmounts{Subtotal: c.TotalMinorUnits, SubtotalTax: *c.TotalTaxMinorUnits, Total: c.TotalMinorUnits, TotalTax: *c.TotalTaxMinorUnits}
			code := c.VATCodeID
			if code == nil {
				net := a.Total
				if c.TotalIncludesTax {
					net -= a.TotalTax
				}
				code = vatCodes.Pick(vat.SoldLine{Net: net, Tax: a.TotalTax, Quantity: 1, TaxKnown: true})
			}
			add(c, code, a)
		case c.VATCodeID != nil:
			rate, _ := vatCodes.Rate(c.VATCodeID)
			add(c, c.VATCodeID, omsDomain.PriceCharge(c.TotalMinorUnits, int64(rate), c.TotalIncludesTax))
		default:
			for _, share := range vatCodes.FollowGoods(goods, c.TotalMinorUnits, c.TotalIncludesTax) {
				add(c, share.VATCodeID, share.Amounts)
			}
		}
	}
	return out
}

// spreadOrderDiscount takes the part of an order-level discount its goods
// lines do not already carry (Subtotal less Total) off them, in proportion
// to their totals, and works their VAT out again at their code's rate. It
// says whether it changed anything.
func spreadOrderDiscount(vatCodes *apptax.OrderCodes, goods []omsDomain.SalesOrderLineItem, discount int64) bool {
	if discount <= 0 {
		return false
	}
	left := discount
	amounts := make([]int64, len(goods))
	for i, g := range goods {
		if carried := g.SubtotalMinorUnits - g.TotalMinorUnits; carried > 0 {
			left -= carried
		}
		amounts[i] = g.TotalMinorUnits
	}
	if left <= 0 {
		return false
	}
	changed := false
	for i, share := range omsDomain.SpreadDiscount(amounts, left) {
		if share == 0 {
			continue
		}
		g := &goods[i]
		rate := int64(-1)
		if r, ok := vatCodes.Rate(g.VATCodeID); ok {
			rate = int64(r)
		}
		a := omsDomain.DiscountLine(omsDomain.LineAmounts{Subtotal: g.SubtotalMinorUnits, SubtotalTax: g.SubtotalTaxMinorUnits,
			Total: g.TotalMinorUnits, TotalTax: g.TotalTaxMinorUnits}, share, rate, g.TotalIncludesTax)
		g.TotalMinorUnits, g.TotalTaxMinorUnits = a.Total, a.TotalTax
		changed = true
	}
	return changed
}

// linesTax is the VAT of an order's lines, goods and charges.
func linesTax(lines ...[]omsDomain.SalesOrderLineItem) int64 {
	var tax int64
	for _, ls := range lines {
		for _, l := range ls {
			tax += l.TotalTaxMinorUnits
		}
	}
	return tax
}
