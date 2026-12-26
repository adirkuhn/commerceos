package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// ProductNameTranslationsRepo names SKUs' products in another language,
// from products.translations (#297 part 4: a customer's message names the
// products in their language when the shop translated them).
type ProductNameTranslationsRepo struct{ db *gorm.DB }

func NewProductNameTranslationsRepo(db *gorm.DB) *ProductNameTranslationsRepo {
	return &ProductNameTranslationsRepo{db: db}
}

// NamesIn is the translated product name of each SKU that has one in l;
// SKUs without are left out.
func (r *ProductNameTranslationsRepo) NamesIn(ctx context.Context, skuIDs []string, l locale.Locale) (map[string]string, error) {
	out := map[string]string{}
	if len(skuIDs) == 0 || !l.Valid() {
		return out, nil
	}
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("productNameTranslations: operation called outside a transaction")
	}
	var rows []struct {
		SKUID string `gorm:"column:sku_id"`
		Name  string
	}
	err := tx.WithContext(ctx).Raw(`SELECT s.id AS sku_id, p.translations -> ? ->> 'name' AS name
		FROM skus s JOIN variants v ON v.id = s.variant_id JOIN products p ON p.id = v.product_id
		WHERE s.id IN ? AND COALESCE(p.translations -> ? ->> 'name', '') <> ''`, string(l), skuIDs, string(l)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("productNameTranslations.NamesIn: %w", err)
	}
	for _, row := range rows {
		out[row.SKUID] = row.Name
	}
	return out, nil
}
