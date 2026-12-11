package channels

import (
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// soldWooLines are the lines of a Woo order that sold something. One sold
// by weight may come without a quantity but with what was charged: it is
// one piece at that amount. Refund lines (a negative quantity) and lines
// of nothing are left out.
func soldWooLines(woo []integrationsDomain.WooOrderLineItem) []integrationsDomain.WooOrderLineItem {
	var sold []integrationsDomain.WooOrderLineItem
	for _, w := range woo {
		if w.Quantity == 0 {
			if total, _ := ParseWooPriceToMinorUnits(w.Total); total <= 0 {
				continue
			}
			w.Quantity, w.Price = 1, w.Total
		}
		if w.Quantity > 0 {
			sold = append(sold, w)
		}
	}
	return sold
}

// missingWooLines are the sold lines of a Woo order that an order's goods
// do not have. Each goods line stands for one Woo line: the one with its
// SKU, else the one with its name -- Woo gives a product's SKU as it is
// now, so it may have changed since the order came in. Of several, the
// one at the same quantity and amount goes first, then at the same
// quantity, then any -- so a line changed on either side is never added a
// second time. extra says the order has a product line Woo does not know:
// it was changed here, and Woo no longer says what it should hold. Free
// lines are always ours.
func missingWooLines(goods []omsDomain.SalesOrderLineItem, woo []integrationsDomain.WooOrderLineItem) (missing []integrationsDomain.WooOrderLineItem, extra bool) {
	type same func(omsDomain.SalesOrderLineItem, integrationsDomain.WooOrderLineItem) bool
	items := []same{
		func(g omsDomain.SalesOrderLineItem, w integrationsDomain.WooOrderLineItem) bool {
			return g.SKUCode != "" && g.SKUCode == w.SKU
		},
		func(g omsDomain.SalesOrderLineItem, w integrationsDomain.WooOrderLineItem) bool {
			return g.Name == w.Name
		},
	}
	amounts := []same{
		func(g omsDomain.SalesOrderLineItem, w integrationsDomain.WooOrderLineItem) bool {
			total, _ := ParseWooPriceToMinorUnits(w.Total)
			return g.Quantity == w.Quantity && g.TotalMinorUnits == total
		},
		func(g omsDomain.SalesOrderLineItem, w integrationsDomain.WooOrderLineItem) bool {
			return g.Quantity == w.Quantity
		},
		func(omsDomain.SalesOrderLineItem, integrationsDomain.WooOrderLineItem) bool { return true },
	}
	sold := soldWooLines(woo)
	known := make([]bool, len(sold))
	matched := make([]bool, len(goods))
	for _, sameItem := range items {
		for _, sameAmount := range amounts {
			for i, g := range goods {
				for j, w := range sold {
					if !matched[i] && !known[j] && sameItem(g, w) && sameAmount(g, w) {
						matched[i], known[j] = true, true
					}
				}
			}
		}
	}
	for i, g := range goods {
		extra = extra || (!matched[i] && !g.IsFree())
	}
	for j, w := range sold {
		if !known[j] {
			missing = append(missing, w)
		}
	}
	return missing, extra
}
