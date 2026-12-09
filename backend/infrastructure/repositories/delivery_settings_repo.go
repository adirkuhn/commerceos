package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type deliverySettingsModel struct {
	TenantID             string    `gorm:"primaryKey;type:uuid"`
	OwnDeliveryMethods   textArray `gorm:"column:own_delivery_methods;type:text[]"`
	ColdChainCategoryIDs textArray `gorm:"column:cold_chain_category_ids;type:text[]"`
	UpdatedAt            time.Time
}

func (deliverySettingsModel) TableName() string { return "delivery_settings" }

// DeliverySettingsRepo stores the tenant's own-delivery settings.
type DeliverySettingsRepo struct{ db *gorm.DB }

var _ deliveriesDomain.SettingsRepository = (*DeliverySettingsRepo)(nil)

func NewDeliverySettingsRepo(db *gorm.DB) *DeliverySettingsRepo { return &DeliverySettingsRepo{db: db} }

func (r *DeliverySettingsRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("deliverySettingsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *DeliverySettingsRepo) Get(ctx context.Context) (*deliveriesDomain.Settings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m deliverySettingsModel
	err = tx.First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("deliverySettingsRepo.Get: %w", err)
	}
	return &deliveriesDomain.Settings{
		TenantID:             m.TenantID,
		OwnDeliveryMethods:   omsDomain.OwnDeliveryMethods(nonNil(m.OwnDeliveryMethods)),
		ColdChainCategoryIDs: nonNil(m.ColdChainCategoryIDs),
		UpdatedAt:            m.UpdatedAt,
	}, nil
}

func (r *DeliverySettingsRepo) Upsert(ctx context.Context, s *deliveriesDomain.Settings) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := deliverySettingsModel{
		TenantID:             s.TenantID,
		OwnDeliveryMethods:   nonNil(s.OwnDeliveryMethods),
		ColdChainCategoryIDs: nonNil(s.ColdChainCategoryIDs),
		UpdatedAt:            s.UpdatedAt,
	}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"own_delivery_methods", "cold_chain_category_ids", "updated_at"}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("deliverySettingsRepo.Upsert: %w", err)
	}
	return nil
}

// nonNil turns a nil list into an empty one, so a NOT NULL text[] column
// gets '{}' rather than NULL, and a read never hands back nil.
func nonNil[T ~[]string](v T) textArray {
	if v == nil {
		return textArray{}
	}
	return textArray(v)
}
