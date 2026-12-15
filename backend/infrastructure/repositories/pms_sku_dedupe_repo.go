package repositories

import (
	"context"
	"fmt"
	"time"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var _ pmsDomain.SKUDedupeStore = (*SKURepo)(nil)

type storedSKURow struct {
	ID          string
	ProductID   string
	ProductName string
	CreatedAt   time.Time
	SKUCode     string
	Barcode     string
	Alias       string
}

// skuDedupeSelect reads a SKU with its product and its barcode aliases
// that scan one unit (an alias of a case of six is not the product).
const skuDedupeSelect = `SELECT s.id, v.product_id, p.name AS product_name, p.created_at, s.sku_code, COALESCE(s.barcode, '') AS barcode,
		COALESCE(a.code, '') AS alias
	FROM skus s
	JOIN variants v ON v.id = s.variant_id
	JOIN products p ON p.id = v.product_id
	LEFT JOIN barcode_aliases a ON a.sku_id = s.id AND a.units_per_scan = 1`

func foldSKURows(rows []storedSKURow) []pmsDomain.StoredSKU {
	at := map[string]int{}
	var out []pmsDomain.StoredSKU
	for _, r := range rows {
		i, ok := at[r.ID]
		if !ok {
			i = len(out)
			at[r.ID] = i
			out = append(out, pmsDomain.StoredSKU{ID: r.ID, ProductID: r.ProductID, ProductName: r.ProductName, ProductCreatedAt: r.CreatedAt, SKUCode: r.SKUCode, Barcode: r.Barcode})
		}
		if r.Alias != "" {
			out[i].Aliases = append(out[i].Aliases, r.Alias)
		}
	}
	return out
}

// SKUsByKeys reads the SKUs of the batch's keys through the expression
// indexes on party_key(sku_code) and gtin_key(barcode / alias code).
func (r *SKURepo) SKUsByKeys(ctx context.Context, codes, gtins []string) ([]pmsDomain.StoredSKU, error) {
	if len(codes) == 0 && len(gtins) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if codes == nil {
		codes = []string{}
	}
	if gtins == nil {
		gtins = []string{}
	}
	var rows []storedSKURow
	err = tx.Raw(skuDedupeSelect+` WHERE s.id IN (
			SELECT id FROM skus WHERE tenant_id = @tenant AND party_key(sku_code) IN @codes
			UNION SELECT id FROM skus WHERE tenant_id = @tenant AND barcode <> '' AND gtin_key(barcode) IN @gtins
			UNION SELECT sku_id FROM barcode_aliases WHERE tenant_id = @tenant AND units_per_scan = 1 AND gtin_key(code) IN @gtins)
		ORDER BY s.id`, map[string]any{"tenant": tenant.IDFromContext(ctx), "codes": append(codes, ""), "gtins": append(gtins, "")}).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("skuRepo.SKUsByKeys: %w", err)
	}
	return foldSKURows(rows), nil
}

// AllSKUs reads every SKU for the duplicates list (one scan, ~20k rows
// for a large catalogue).
func (r *SKURepo) AllSKUs(ctx context.Context) ([]pmsDomain.StoredSKU, map[string]int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, nil, err
	}
	var rows []storedSKURow
	if err := tx.Raw(skuDedupeSelect + ` ORDER BY p.created_at, p.id, s.id`).Scan(&rows).Error; err != nil {
		return nil, nil, fmt.Errorf("skuRepo.AllSKUs: %w", err)
	}
	created := map[string]int{}
	for _, row := range rows {
		if _, ok := created[row.ProductID]; !ok {
			created[row.ProductID] = len(created)
		}
	}
	return foldSKURows(rows), created, nil
}

// Channels reads the providers each product is listed on.
func (r *SKURepo) Channels(ctx context.Context, productIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(productIDs) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct{ ProductID, Provider string }
	if err := tx.Raw(`SELECT DISTINCT product_id, provider FROM product_channel_listings WHERE product_id IN ? ORDER BY product_id, provider`,
		productIDs).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("skuRepo.Channels: %w", err)
	}
	for _, row := range rows {
		out[row.ProductID] = append(out[row.ProductID], row.Provider)
	}
	return out, nil
}
