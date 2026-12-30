package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// WooCategoriesRepo is the category last sent to each Woo product (#402):
// woo_product_categories_sent.
type WooCategoriesRepo struct{}

func NewWooCategoriesRepo() *WooCategoriesRepo { return &WooCategoriesRepo{} }

type wooProductCategorySentModel struct {
	TenantID      string    `gorm:"column:tenant_id"`
	ConnectionID  string    `gorm:"column:connection_id;primaryKey"`
	ExternalID    string    `gorm:"column:external_id;primaryKey"`
	WooCategoryID string    `gorm:"column:woo_category_id"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

func (wooProductCategorySentModel) TableName() string { return "woo_product_categories_sent" }

func (r *WooCategoriesRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("wooCategories: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// SentCategory is the Woo category id last sent to the product ("" sent
// without one); found false when nothing was recorded.
func (r *WooCategoriesRepo) SentCategory(ctx context.Context, connectionID, externalID string) (string, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", false, err
	}
	var rows []wooProductCategorySentModel
	if err := tx.Where("connection_id = ? AND external_id = ?", connectionID, externalID).Limit(1).Find(&rows).Error; err != nil {
		return "", false, fmt.Errorf("wooCategories.SentCategory: %w", err)
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	return rows[0].WooCategoryID, true, nil
}

// SaveSentCategory keeps the category last sent to the Woo product.
func (r *WooCategoriesRepo) SaveSentCategory(ctx context.Context, connectionID, externalID, categoryID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	row := wooProductCategorySentModel{TenantID: tenant.IDFromContext(ctx), ConnectionID: connectionID, ExternalID: externalID,
		WooCategoryID: categoryID, UpdatedAt: time.Now()}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "connection_id"}, {Name: "external_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"woo_category_id", "updated_at"}),
	}).Create(&row).Error
	if err != nil {
		return fmt.Errorf("wooCategories.SaveSentCategory: %w", err)
	}
	return nil
}
