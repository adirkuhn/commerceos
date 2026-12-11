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
		"a line Woo does not have":    {[]goods{cheese, {Name: "Bread", Quantity: 1}}, []woo{wooCheese}, nil, true},
		"a free line is ours":         {[]goods{cheese, {Name: "Note", Kind: omsDomain.LineKindFree, Quantity: 1}}, []woo{wooCheese}, nil, false},
		"a refund line is no product": {[]goods{cheese}, []woo{wooCheese, {Name: "Wine", Quantity: -1, Total: "-14.99"}}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			missing, extra := missingWooLines(tc.goods, tc.woo)
			assert.Equal(t, tc.missing, missing)
			assert.Equal(t, tc.extra, extra)
		})
	}
}
