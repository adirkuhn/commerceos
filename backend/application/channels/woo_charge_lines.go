package channels

import (
	"strings"
	"time"

	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// wooCharge is a Woo order's shipping line or fee in minor units: Net
// without its tax, Tax what Woo charged on it.
type wooCharge struct {
	Kind     omsDomain.LineKind
	Name     string
	Net, Tax int64
	// TaxClass is a fee's Woo tax class; nil for shipping, which is coded
	// by the rate it charged alone.
	TaxClass *string
}

// wooCharges are an order's charges as Woo sent them: one per shipping
// line and per fee (a negative discount fee too). An order read without
// its shipping lines but with a shipping total has that total as one
// shipping charge. A charge of nothing is left out.
func wooCharges(wo integrationsDomain.WooOrder) []wooCharge {
	var out []wooCharge
	add := func(c wooCharge) {
		if c.Net != 0 || c.Tax != 0 {
			out = append(out, c)
		}
	}
	if len(wo.ShippingLines) == 0 {
		net, _ := ParseWooPriceToMinorUnits(wo.ShippingTotal)
		tax, _ := ParseWooPriceToMinorUnits(wo.ShippingTax)
		add(wooCharge{Kind: omsDomain.LineKindShipping, Name: wo.ShippingMethodTitle, Net: net, Tax: tax})
	}
	for _, l := range wo.ShippingLines {
		net, _ := ParseWooPriceToMinorUnits(l.Total)
		tax, _ := ParseWooPriceToMinorUnits(l.TotalTax)
		add(wooCharge{Kind: omsDomain.LineKindShipping, Name: strings.TrimSpace(l.MethodTitle), Net: net, Tax: tax})
	}
	for _, f := range wo.FeeLines {
		net, _ := ParseWooPriceToMinorUnits(f.Total)
		tax, _ := ParseWooPriceToMinorUnits(f.TotalTax)
		class := f.TaxClass
		add(wooCharge{Kind: omsDomain.LineKindFee, Name: strings.TrimSpace(f.Name), Net: net, Tax: tax, TaxClass: &class})
	}
	return out
}

// wooChargeTotals are what the order's old shipping and fee columns hold
// for charges: the sums without tax, the fees' names.
func wooChargeTotals(charges []wooCharge) omsDomain.ChargeTotals {
	lines := make([]omsDomain.SalesOrderLineItem, len(charges))
	for i, c := range charges {
		lines[i] = omsDomain.SalesOrderLineItem{Kind: c.Kind, Name: c.Name, TotalMinorUnits: c.Net}
	}
	return omsDomain.ChargeTotalsOf(lines)
}

// wooChargeLineItems are an order's charge lines, each coded by the tax
// Woo charged on it (a fee's tax class first), like its goods; a charge
// no code fits is counted for OrderCodes.Done. One Woo charged at 0%
// beside taxed goods (a shop's 0% shipping class) follows the goods' VAT
// out of its amount: the order's total stays, and addedTax is the VAT
// that adds to the order.
func wooChargeLineItems(vatCodes *apptax.OrderCodes, tenantID string, goods []omsDomain.SalesOrderLineItem, charges []wooCharge, now time.Time) (lines []omsDomain.SalesOrderLineItem, addedTax int64) {
	lines = make([]omsDomain.SalesOrderLineItem, 0, len(charges))
	taxed := goodsTaxed(goods)
	for _, c := range charges {
		sold := vat.SoldLine{Net: c.Net, Tax: c.Tax, Quantity: 1, TaxKnown: true}
		if c.TaxClass != nil {
			sold.ClassCodeID = vatCodes.Class(wooTaxClassSlugs(*c.TaxClass)...)
		}
		line := omsDomain.SalesOrderLineItem{
			TenantID: tenantID, Kind: c.Kind, Name: c.Name, Quantity: 1, StockStatus: omsDomain.StockStatusDecremented, CreatedAt: now,
		}
		if taxed && wooChargeFollowsGoods(vatCodes, c, sold.ClassCodeID) {
			shares, tax := goodsVATLines(vatCodes, line, goods, c.Net)
			lines = append(lines, shares...)
			addedTax += tax
			continue
		}
		line.PriceMinorUnits, line.SubtotalMinorUnits, line.SubtotalTaxMinorUnits = c.Net, c.Net, c.Tax
		line.TotalMinorUnits, line.TotalTaxMinorUnits, line.VATCodeID = c.Net, c.Tax, vatCodes.Pick(sold)
		lines = append(lines, line)
	}
	return lines, addedTax
}

// goodsTaxed says whether any of the goods were charged VAT.
func goodsTaxed(goods []omsDomain.SalesOrderLineItem) bool {
	for _, g := range goods {
		if g.TotalTaxMinorUnits != 0 {
			return true
		}
	}
	return false
}

// wooChargeFollowsGoods says whether a charge beside taxed goods takes
// their VAT: one Woo charged no tax on. Not when money is taken off (a
// gift card paid with carries no VAT), nor when the shop linked the fee's
// class to a 0% code itself (a bottle deposit).
func wooChargeFollowsGoods(vatCodes *apptax.OrderCodes, c wooCharge, classCodeID *string) bool {
	if !vatCodes.Uses() || c.Tax != 0 || c.Net <= 0 {
		return false
	}
	rate, linked := vatCodes.Rate(classCodeID)
	return !linked || rate != 0
}

// goodsVATLines are a charge whose amount holds no VAT yet, following the
// goods' VAT out of that amount: line once per VAT code of the goods. tax
// is the VAT they carry together.
func goodsVATLines(vatCodes *apptax.OrderCodes, line omsDomain.SalesOrderLineItem, goods []omsDomain.SalesOrderLineItem, amount int64) (lines []omsDomain.SalesOrderLineItem, tax int64) {
	for _, share := range vatCodes.FollowGoods(goods, amount, true) {
		l, a := line, share.Amounts
		l.PriceMinorUnits, l.SubtotalMinorUnits, l.SubtotalTaxMinorUnits = a.Total, a.Subtotal, a.SubtotalTax
		l.TotalMinorUnits, l.TotalTaxMinorUnits, l.TotalIncludesTax, l.VATCodeID = a.Total, a.TotalTax, true, share.VATCodeID
		lines = append(lines, l)
		tax += a.TotalTax
	}
	return lines, tax
}
