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
// no code fits is counted for OrderCodes.Done.
func wooChargeLineItems(vatCodes *apptax.OrderCodes, tenantID string, charges []wooCharge, now time.Time) []omsDomain.SalesOrderLineItem {
	out := make([]omsDomain.SalesOrderLineItem, 0, len(charges))
	for _, c := range charges {
		sold := vat.SoldLine{Net: c.Net, Tax: c.Tax, Quantity: 1, TaxKnown: true}
		if c.TaxClass != nil {
			sold.ClassCodeID = vatCodes.Class(wooTaxClassSlugs(*c.TaxClass)...)
		}
		out = append(out, omsDomain.SalesOrderLineItem{
			TenantID: tenantID, Kind: c.Kind, Name: c.Name, Quantity: 1, StockStatus: omsDomain.StockStatusDecremented,
			PriceMinorUnits: c.Net, SubtotalMinorUnits: c.Net, SubtotalTaxMinorUnits: c.Tax,
			TotalMinorUnits: c.Net, TotalTaxMinorUnits: c.Tax, VATCodeID: vatCodes.Pick(sold), CreatedAt: now,
		})
	}
	return out
}
