package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ProductCreateKeyRepo keeps which product a create request's
// idempotency key made (pmsDomain.ProductCreateKeyRepository).
type ProductCreateKeyRepo struct{ products *ProductRepo }

func NewProductCreateKeyRepo(db *gorm.DB) *ProductCreateKeyRepo {
	return &ProductCreateKeyRepo{products: NewProductRepo(db)}
}

type productCreateKeyModel struct {
	TenantID           string  `gorm:"type:uuid"`
	UserID             *string `gorm:"type:uuid"`
	IdempotencyKey     string
	ProductID          string `gorm:"type:uuid"`
	RequestFingerprint string
}

func (productCreateKeyModel) TableName() string { return "pms_product_create_keys" }

// keyTTL is pmsDomain.ProductCreateKeyTTL for Postgres.
var keyTTL = fmt.Sprintf("%d seconds", int64(pmsDomain.ProductCreateKeyTTL.Seconds()))

// ProductForCreateKey takes a transaction lock on the user's key first,
// so two requests with the same key run one after the other: the second
// sees the product the first made.
func (r *ProductCreateKeyRepo) ProductForCreateKey(ctx context.Context, key pmsDomain.ProductCreateKey) (pmsDomain.ProductMadeWithKey, error) {
	tx, err := r.products.tx(ctx)
	if err != nil {
		return pmsDomain.ProductMadeWithKey{}, err
	}
	tenantID := tenant.IDFromContext(ctx)
	if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "pms.product_create_key:"+tenantID+":"+key.UserID+":"+key.Key).Error; err != nil {
		return pmsDomain.ProductMadeWithKey{}, fmt.Errorf("lock product create key: %w", err)
	}
	var m productCreateKeyModel
	q := tx.Where("tenant_id = ? AND idempotency_key = ? AND created_at > NOW() - ?::interval", tenantID, key.Key, keyTTL)
	if key.UserID == "" {
		q = q.Where("user_id IS NULL")
	} else {
		q = q.Where("user_id = ?", key.UserID)
	}
	err = q.Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return pmsDomain.ProductMadeWithKey{}, nil
	}
	if err != nil {
		return pmsDomain.ProductMadeWithKey{}, fmt.Errorf("get product create key: %w", err)
	}
	return pmsDomain.ProductMadeWithKey{ProductID: m.ProductID, Fingerprint: m.RequestFingerprint}, nil
}

// RememberCreateKey forgets the tenant's keys older than
// pmsDomain.ProductCreateKeyTTL first (pms_product_create_keys_created_idx),
// so the table holds about a day of keys and an expired key can be used
// again.
func (r *ProductCreateKeyRepo) RememberCreateKey(ctx context.Context, key pmsDomain.ProductCreateKey, made pmsDomain.ProductMadeWithKey) error {
	tx, err := r.products.tx(ctx)
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	if err := tx.Exec(`DELETE FROM pms_product_create_keys WHERE tenant_id = ? AND created_at <= NOW() - ?::interval`, tenantID, keyTTL).Error; err != nil {
		return fmt.Errorf("forget old product create keys: %w", err)
	}
	m := productCreateKeyModel{TenantID: tenantID, IdempotencyKey: key.Key, ProductID: made.ProductID, RequestFingerprint: made.Fingerprint}
	if key.UserID != "" {
		m.UserID = &key.UserID
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("remember product create key: %w", err)
	}
	return nil
}
