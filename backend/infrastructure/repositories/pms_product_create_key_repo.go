package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ProductCreateKeyRepo keeps which product a create request's
// idempotency key made (pmsDomain.ProductCreateKeyRepository).
type ProductCreateKeyRepo struct{ products *ProductRepo }

func NewProductCreateKeyRepo(db *gorm.DB) *ProductCreateKeyRepo {
	return &ProductCreateKeyRepo{products: NewProductRepo(db)}
}

type productCreateKeyModel struct {
	TenantID       string `gorm:"primaryKey;type:uuid"`
	IdempotencyKey string `gorm:"primaryKey"`
	ProductID      string `gorm:"type:uuid"`
}

func (productCreateKeyModel) TableName() string { return "pms_product_create_keys" }

// ProductForCreateKey takes a transaction lock on the tenant's key first,
// so two requests with the same key run one after the other: the second
// sees the product the first made.
func (r *ProductCreateKeyRepo) ProductForCreateKey(ctx context.Context, key string) (string, error) {
	tx, err := r.products.tx(ctx)
	if err != nil {
		return "", err
	}
	tenantID := tenant.IDFromContext(ctx)
	if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "pms.product_create_key:"+tenantID+":"+key).Error; err != nil {
		return "", fmt.Errorf("lock product create key: %w", err)
	}
	var m productCreateKeyModel
	err = tx.Where("tenant_id = ? AND idempotency_key = ?", tenantID, key).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get product create key: %w", err)
	}
	return m.ProductID, nil
}

func (r *ProductCreateKeyRepo) RememberCreateKey(ctx context.Context, key, productID string) error {
	tx, err := r.products.tx(ctx)
	if err != nil {
		return err
	}
	m := productCreateKeyModel{TenantID: tenant.IDFromContext(ctx), IdempotencyKey: key, ProductID: productID}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("remember product create key: %w", err)
	}
	return nil
}
