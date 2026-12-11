package channels

import (
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// missingWooLines are the lines of a Woo order that an order's goods do
// not have. Each goods line stands for one Woo line: the same item first
// at the same quantity and amount, then at the same quantity, then at any
// -- so a line changed on either side is never added a second time.
// extra says the order has a product line Woo does not know: it was
// changed here, and Woo no longer says what it should hold. Free lines
// are always ours. Woo's refund lines (no quantity) are never missing.
func missingWooLines(goods []omsDomain.SalesOrderLineItem, woo []integrationsDomain.WooOrderLineItem) (missing []integrationsDomain.WooOrderLineItem, extra bool) {
	sameItem := func(g omsDomain.SalesOrderLineItem, w integrationsDomain.WooOrderLineItem) bool {
		if g.SKUCode != "" && w.SKU != "" {
			return g.SKUCode == w.SKU
		}
		return g.Name == w.Name
	}
	passes := []func(omsDomain.SalesOrderLineItem, integrationsDomain.WooOrderLineItem) bool{
		func(g omsDomain.SalesOrderLineItem, w integrationsDomain.WooOrderLineItem) bool {
			total, _ := ParseWooPriceToMinorUnits(w.Total)
			return sameItem(g, w) && g.Quantity == w.Quantity && g.TotalMinorUnits == total
		},
		func(g omsDomain.SalesOrderLineItem, w integrationsDomain.WooOrderLineItem) bool {
			return sameItem(g, w) && g.Quantity == w.Quantity
		},
		sameItem,
	}
	known := make([]bool, len(woo))
	matched := make([]bool, len(goods))
	for _, same := range passes {
		for i, g := range goods {
			for j, w := range woo {
				if !matched[i] && !known[j] && w.Quantity > 0 && same(g, w) {
					matched[i], known[j] = true, true
				}
			}
		}
	}
	for i, g := range goods {
		extra = extra || (!matched[i] && !g.IsFree())
	}
	for j, w := range woo {
		if !known[j] && w.Quantity > 0 {
			missing = append(missing, w)
		}
	}
	return missing, extra
}
