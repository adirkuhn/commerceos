package actions

import (
	"context"
	"fmt"

	apppms "github.com/adirkuhn/commerceos/application/pms"
)

// pricedLine is a line the model asked for, priced from the catalog.
type pricedLine struct {
	quoteLineArgs
	Row apppms.PriceListRow
	// List is the catalog price (the sale price while one runs); Unit is
	// what the line charges: List less the discount, or the stated price.
	List, Unit int64
}

// priceLines prices lines the way the admin's quote editor does: the
// catalog (sale) price less the discount in basis points, unless the user
// stated a price. Every line must be an active SKU of its product, and all
// in one currency.
func priceLines(ctx context.Context, prices priceLister, lines []quoteLineArgs, bp int) (out []pricedLine, currency string, inclTax bool, err error) {
	priced, err := prices.Execute(ctx, apppms.ListPriceListInput{Page: 1, PerPage: maxQuoteLines, ProductIDs: productIDs(lines)})
	if err != nil {
		return nil, "", false, fmt.Errorf("load prices: %w", err)
	}
	rows := make(map[string]apppms.PriceListRow, len(priced.Rows))
	for _, r := range priced.Rows {
		rows[r.SKUID] = r
	}
	for i, l := range lines {
		row, ok := rows[l.SKUID]
		if !ok || row.ProductID != l.ProductID {
			return nil, "", false, fmt.Errorf("line %d: sku %s is not an active SKU of product %s -- check it with get_product", i+1, l.SKUID, l.ProductID)
		}
		if currency == "" {
			currency = row.CurrencyCode
		} else if row.CurrencyCode != currency {
			return nil, "", false, fmt.Errorf("line %d: priced in %s while earlier lines are in %s -- a document has one currency", i+1, row.CurrencyCode, currency)
		}
		list := row.PriceMinorUnits
		if row.SalePriceMinorUnits != nil {
			list = *row.SalePriceMinorUnits
		}
		unit := applyDiscount(list, bp)
		if l.UnitPriceMinorUnits != nil {
			unit = *l.UnitPriceMinorUnits
		}
		out = append(out, pricedLine{quoteLineArgs: l, Row: row, List: list, Unit: unit})
	}
	return out, currency, priced.PricesIncludeTax, nil
}

func (l pricedLine) preview() quoteLinePreview {
	return quoteLinePreview{
		ProductID: l.ProductID, SKUID: l.SKUID, ProductName: l.Row.ProductName, VariantName: l.Row.VariantName, SKUCode: l.Row.SKUCode,
		Quantity: l.Quantity, ListPriceMinorUnits: l.List, UnitPriceMinorUnits: l.Unit, LineTotalMinorUnits: l.Unit * l.Quantity,
	}
}

// lineSchema is a product line as the model passes it.
func lineSchema() map[string]any {
	return object(map[string]any{
		"product_id": str("The product's id (from search or get_product)."),
		"sku_id":     str("The SKU's id (from get_product)."),
		"quantity":   map[string]any{"type": "integer", "minimum": 1, "description": "How many units."},
		"unit_price_minor_units": map[string]any{"type": "integer", "minimum": 0,
			"description": "Only when the user stated a price per unit, in cents. Leave out to use the shop's price with the discount."},
	}, "product_id", "sku_id", "quantity")
}

// checkLines checks the lines and discount the model passed.
func checkLines(lines []quoteLineArgs, discountPercent float64) error {
	switch {
	case len(lines) == 0:
		return fmt.Errorf("%w: at least one line is required", ErrInvalidArguments)
	case len(lines) > maxQuoteLines:
		return fmt.Errorf("%w: at most %d lines", ErrInvalidArguments, maxQuoteLines)
	case discountPercent < 0 || discountPercent > 100:
		return fmt.Errorf("%w: discount_percent must be between 0 and 100", ErrInvalidArguments)
	}
	for i, l := range lines {
		if l.ProductID == "" || l.SKUID == "" {
			return fmt.Errorf("%w: line %d needs product_id and sku_id", ErrInvalidArguments, i+1)
		}
		if l.Quantity < 1 {
			return fmt.Errorf("%w: line %d quantity must be at least 1", ErrInvalidArguments, i+1)
		}
		if l.UnitPriceMinorUnits != nil && *l.UnitPriceMinorUnits < 0 {
			return fmt.Errorf("%w: line %d price can't be negative", ErrInvalidArguments, i+1)
		}
	}
	return nil
}
