package channels

import (
	"testing"

	"github.com/stretchr/testify/assert"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestMissingWooLines(t *testing.T) {
	type goods = omsDomain.SalesOrderLineItem
	type woo = integrationsDomain.WooOrderLineItem
	cheese := goods{Name: "Cheese", SKUCode: "CH-1", Quantity: 1, TotalMinorUnits: 1000}
	wooCheese := woo{Name: "Cheese", SKU: "CH-1", Quantity: 1, Total: "10.00"}
	wooWine := woo{Name: "Wine", Quantity: 1, Total: "14.99"}

	for name, tc := range map[string]struct {
		goods   []goods
		woo     []woo
		missing []woo
		extra   bool
	}{
		"the dropped line":                    {[]goods{cheese}, []woo{wooCheese, wooWine}, []woo{wooWine}, false},
		"no lines at all":                     {nil, []woo{wooCheese, wooWine}, []woo{wooCheese, wooWine}, false},
		"nothing missing":                     {[]goods{cheese}, []woo{wooCheese}, nil, false},
		"the same item sold on two lines":     {[]goods{cheese}, []woo{wooCheese, wooCheese}, []woo{wooCheese}, false},
		"matched by name without a SKU code":  {[]goods{{Name: "Wine", Quantity: 1, TotalMinorUnits: 1499}}, []woo{wooWine}, nil, false},
		"an amount changed is the same line":  {[]goods{cheese}, []woo{{Name: "Cheese", SKU: "CH-1", Quantity: 1, Total: "9.00"}}, nil, false},
		"a quantity changed is the same line": {[]goods{cheese}, []woo{{Name: "Cheese", SKU: "CH-1", Quantity: 2, Total: "20.00"}}, nil, false},
		"the exact line is matched first": {[]goods{cheese}, []woo{{Name: "Cheese", SKU: "CH-1", Quantity: 2, Total: "20.00"}, wooCheese},
			[]woo{{Name: "Cheese", SKU: "CH-1", Quantity: 2, Total: "20.00"}}, false},
		"a line Woo does not have":                       {[]goods{cheese, {Name: "Bread", Quantity: 1}}, []woo{wooCheese}, nil, true},
		"a free line is ours":                            {[]goods{cheese, {Name: "Note", Kind: omsDomain.LineKindFree, Quantity: 1}}, []woo{wooCheese}, nil, false},
		"an SKU changed in Woo is the same line by name": {[]goods{cheese}, []woo{{Name: "Cheese", SKU: "CH-2", Quantity: 1, Total: "10.00"}, wooWine}, []woo{wooWine}, false},
		"the same SKU goes before the same name": {[]goods{cheese}, []woo{{Name: "Cheese", SKU: "CH-2", Quantity: 1, Total: "10.00"}, {Name: "Old cheese", SKU: "CH-1", Quantity: 3, Total: "30.00"}},
			[]woo{{Name: "Cheese", SKU: "CH-2", Quantity: 1, Total: "10.00"}}, false},
		"another SKU and another name is another item": {[]goods{cheese}, []woo{{Name: "Bread", SKU: "BR-1", Quantity: 1, Total: "10.00"}},
			[]woo{{Name: "Bread", SKU: "BR-1", Quantity: 1, Total: "10.00"}}, true},
		"sold by weight, without a quantity": {[]goods{cheese}, []woo{wooCheese, {Name: "Meat by the kilo", Total: "13.26", TotalTax: "1.19"}},
			[]woo{{Name: "Meat by the kilo", Quantity: 1, Price: "13.26", Total: "13.26", TotalTax: "1.19"}}, false},
		"nothing sold and nothing charged": {[]goods{cheese}, []woo{wooCheese, {Name: "Meat by the kilo", Total: "0.00"}}, nil, false},
		"a refund line is no product":      {[]goods{cheese}, []woo{wooCheese, {Name: "Wine", Quantity: -1, Total: "-14.99"}}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			missing, extra := missingWooLines(tc.goods, tc.woo)
			assert.Equal(t, tc.missing, missing)
			assert.Equal(t, tc.extra, extra)
		})
	}
}
