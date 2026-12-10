package repositories

import (
	"context"
	"fmt"
)

// CategoryIDs maps each of productIDs to its category id; a product with
// no category, or not found, is left out.
func (r *ProductRepo) CategoryIDs(ctx context.Context, productIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(productIDs) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string
		CategoryID string
	}
	err = tx.Model(&productModel{}).Select("id, category_id").
		Where("id IN ? AND category_id IS NOT NULL", productIDs).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("productRepo.CategoryIDs: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = row.CategoryID
	}
	return out, nil
}
