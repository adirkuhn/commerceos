package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type deliveryRoutingModel struct {
	TenantID        string `gorm:"primaryKey;type:uuid"`
	APIKeyEncrypted string `gorm:"column:api_key_encrypted"`
	UpdatedAt       time.Time
}

func (deliveryRoutingModel) TableName() string { return "delivery_routing" }

// DeliveryRoutingRepo stores the tenant's encrypted route planner key.
type DeliveryRoutingRepo struct{ db *gorm.DB }

var _ deliveriesDomain.RoutingKeyRepository = (*DeliveryRoutingRepo)(nil)

func NewDeliveryRoutingRepo(db *gorm.DB) *DeliveryRoutingRepo { return &DeliveryRoutingRepo{db: db} }

func (r *DeliveryRoutingRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("deliveryRoutingRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *DeliveryRoutingRepo) Get(ctx context.Context) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var m deliveryRoutingModel
	err = tx.First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("deliveryRoutingRepo.Get: %w", err)
	}
	return m.APIKeyEncrypted, nil
}

func (r *DeliveryRoutingRepo) Set(ctx context.Context, encrypted string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := deliveryRoutingModel{TenantID: tenant.IDFromContext(ctx), APIKeyEncrypted: encrypted, UpdatedAt: at}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"api_key_encrypted", "updated_at"}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("deliveryRoutingRepo.Set: %w", err)
	}
	return nil
}

func (r *DeliveryRoutingRepo) Delete(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("tenant_id = ?", tenant.IDFromContext(ctx)).Delete(&deliveryRoutingModel{}).Error; err != nil {
		return fmt.Errorf("deliveryRoutingRepo.Delete: %w", err)
	}
	return nil
}
