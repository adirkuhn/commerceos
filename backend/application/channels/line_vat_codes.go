package channels

import (
	"context"

	apptax "github.com/adirkuhn/commerceos/application/tax"
)

// lineVATCodes is application/tax.SalesLineCodes: the VAT codes of an
// imported order's lines, read once per order.
type lineVATCodes interface {
	ForOrder(ctx context.Context, provider string) (*apptax.OrderCodes, error)
}

// wooTaxClassSlugs are the slugs a Woo line's tax class may be linked
// under: Woo calls its standard class "" on a line or product and
// "standard" in its rate table.
func wooTaxClassSlugs(class string) []string {
	switch class {
	case "":
		return []string{"", "standard"}
	case "standard":
		return []string{"standard", ""}
	}
	return []string{class}
}
