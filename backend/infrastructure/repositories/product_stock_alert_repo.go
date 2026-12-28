package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// ProductStockAlertRepo reads a product's stock against its low line and
// keeps its last standing (product_stock_standings, #341).
type ProductStockAlertRepo struct{}

func NewProductStockAlertRepo() *ProductStockAlertRepo { return &ProductStockAlertRepo{} }

var (
	_ pmsDomain.ProductStockReader      = (*ProductStockAlertRepo)(nil)
	_ pmsDomain.StockStandingRepository = (*ProductStockAlertRepo)(nil)
)

func stockAlertTx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("productStockAlertRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

type productStockRow struct {
	ProductID string
	Name      string
	SKUCode   string
	ImageURL  string
	Status    string
	Total     int64
	Threshold int64
}

func (ProductStockAlertRepo) StockOfSKU(ctx context.Context, skuID string) (*pmsDomain.ProductStock, error) {
	tx, err := stockAlertTx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []productStockRow
	err = tx.Raw(`
		SELECT products.id AS product_id, products.name, s.sku_code, COALESCE(fm.url, pm.url, '') AS image_url, products.status,
		       `+productStockTotalSQL+` AS total, `+productLowStockThresholdSQL+` AS threshold
		FROM skus s
		JOIN variants v ON v.id = s.variant_id
		JOIN products ON products.id = v.product_id
		LEFT JOIN media fm ON fm.id = v.featured_media_id
		LEFT JOIN LATERAL (
			SELECT m.url FROM media m WHERE m.product_id = products.id ORDER BY m.position, m.created_at LIMIT 1
		) pm ON true
		WHERE s.id = ?`, settingsDomain.DefaultLowStockThreshold, skuID).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("productStockAlertRepo.StockOfSKU: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	r := rows[0]
	return &pmsDomain.ProductStock{ProductID: r.ProductID, Name: r.Name, SKUCode: r.SKUCode, ImageURL: r.ImageURL,
		Archived: r.Status == string(pmsDomain.ProductStatusArchived), Total: r.Total, Threshold: r.Threshold}, nil
}

// Swap claims the row first (a product never recorded is inserted), then
// locks it, so two changes of one product at once are told in turn.
func (ProductStockAlertRepo) Swap(ctx context.Context, productID string, now pmsDomain.StockStanding) (pmsDomain.StockStanding, bool, error) {
	tx, err := stockAlertTx(ctx)
	if err != nil {
		return "", false, err
	}
	ins := tx.Exec(`INSERT INTO product_stock_standings (tenant_id, product_id, standing, updated_at)
		VALUES (NULLIF(?, '')::uuid, ?, ?, ?) ON CONFLICT (product_id) DO NOTHING`,
		tenant.IDFromContext(ctx), productID, string(now), time.Now())
	if ins.Error != nil {
		return "", false, fmt.Errorf("productStockAlertRepo.Swap: %w", ins.Error)
	}
	if ins.RowsAffected == 1 {
		return "", false, nil
	}
	var before string
	if err := tx.Raw(`SELECT standing FROM product_stock_standings WHERE product_id = ? FOR UPDATE`, productID).Row().Scan(&before); err != nil {
		return "", false, fmt.Errorf("productStockAlertRepo.Swap: %w", err)
	}
	if err := tx.Exec(`UPDATE product_stock_standings SET standing = ?, updated_at = ? WHERE product_id = ?`, string(now), time.Now(), productID).Error; err != nil {
		return "", false, fmt.Errorf("productStockAlertRepo.Swap: %w", err)
	}
	return pmsDomain.StockStanding(before), true, nil
}
