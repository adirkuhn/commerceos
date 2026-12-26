package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type salesOrderRefundSettingModel struct {
	TenantID  string    `gorm:"column:tenant_id;primaryKey;type:uuid"`
	Route     string    `gorm:"column:route;primaryKey"`
	Automatic bool      `gorm:"column:automatic;not null"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null"`
}

func (salesOrderRefundSettingModel) TableName() string { return "sales_order_refund_settings" }

// AutoRefundSettingsRepo implements omsDomain.AutoRefundSettingsRepository.
type AutoRefundSettingsRepo struct{ db *gorm.DB }

var _ omsDomain.AutoRefundSettingsRepository = (*AutoRefundSettingsRepo)(nil)

func NewAutoRefundSettingsRepo(db *gorm.DB) *AutoRefundSettingsRepo {
	return &AutoRefundSettingsRepo{db: db}
}

func (r *AutoRefundSettingsRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("autoRefundSettingsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *AutoRefundSettingsRepo) Get(ctx context.Context) (omsDomain.AutoRefundSettings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderRefundSettingModel
	if err := tx.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("autoRefundSettingsRepo.Get: %w", err)
	}
	out := omsDomain.AutoRefundSettings{}
	for _, row := range rows {
		out[row.Route] = row.Automatic
	}
	return out, nil
}

func (r *AutoRefundSettingsRepo) Set(ctx context.Context, route string, automatic bool) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	if tenantID == "" {
		return errors.New("autoRefundSettingsRepo.Set: no tenant in context")
	}
	row := salesOrderRefundSettingModel{TenantID: tenantID, Route: route, Automatic: automatic, UpdatedAt: time.Now()}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "route"}},
		DoUpdates: clause.AssignmentColumns([]string{"automatic", "updated_at"}),
	}).Create(&row).Error; err != nil {
		return fmt.Errorf("autoRefundSettingsRepo.Set: %w", err)
	}
	return nil
}
