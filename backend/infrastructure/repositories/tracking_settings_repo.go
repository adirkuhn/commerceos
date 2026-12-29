package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// TrackingSettingsRepo keeps which orders get the parcel messages
// (message_tracking_settings, #343).
type TrackingSettingsRepo struct{}

func NewTrackingSettingsRepo() *TrackingSettingsRepo { return &TrackingSettingsRepo{} }

var _ mcDomain.TrackingSettingsRepository = (*TrackingSettingsRepo)(nil)

type trackingSettingsModel struct {
	TenantID    string `gorm:"column:tenant_id;type:uuid;primaryKey"`
	WooCommerce bool   `gorm:"column:woocommerce"`
	// WooCommerceRefunds: woocommerce_refunds (#342).
	WooCommerceRefunds bool      `gorm:"column:woocommerce_refunds"`
	UpdatedAt          time.Time `gorm:"column:updated_at"`
}

func (trackingSettingsModel) TableName() string { return "message_tracking_settings" }

func trackingTx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("trackingSettingsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (TrackingSettingsRepo) Get(ctx context.Context) (mcDomain.TrackingSettings, error) {
	tx, err := trackingTx(ctx)
	if err != nil {
		return mcDomain.TrackingSettings{}, err
	}
	var rows []trackingSettingsModel
	if err := tx.Where("tenant_id = NULLIF(?, '')::uuid", tenant.IDFromContext(ctx)).Limit(1).Find(&rows).Error; err != nil {
		return mcDomain.TrackingSettings{}, fmt.Errorf("trackingSettingsRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return mcDomain.TrackingSettings{TenantID: tenant.IDFromContext(ctx)}, nil
	}
	return mcDomain.TrackingSettings{TenantID: rows[0].TenantID, WooCommerce: rows[0].WooCommerce, WooCommerceRefunds: rows[0].WooCommerceRefunds}, nil
}

func (TrackingSettingsRepo) Save(ctx context.Context, s mcDomain.TrackingSettings) error {
	tx, err := trackingTx(ctx)
	if err != nil {
		return err
	}
	m := trackingSettingsModel{TenantID: tenant.IDFromContext(ctx), WooCommerce: s.WooCommerce, WooCommerceRefunds: s.WooCommerceRefunds, UpdatedAt: time.Now()}
	err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}}, DoUpdates: clause.AssignmentColumns([]string{"woocommerce", "woocommerce_refunds", "updated_at"})}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("trackingSettingsRepo.Save: %w", err)
	}
	return nil
}
