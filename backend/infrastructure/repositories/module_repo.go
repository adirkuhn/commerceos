package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type moduleModel struct {
	TenantID  string    `gorm:"column:tenant_id;primaryKey;type:uuid"`
	Module    string    `gorm:"column:module;primaryKey"`
	Enabled   bool      `gorm:"column:enabled"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (moduleModel) TableName() string { return "tenant_modules" }

// ModuleRepo implements settings.ModuleRepository.
type ModuleRepo struct{ db *gorm.DB }

func NewModuleRepo(db *gorm.DB) *ModuleRepo { return &ModuleRepo{db: db} }

func (r *ModuleRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("moduleRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// Choices are the tenant's saved choices; rows for modules CommerceOS no
// longer has are skipped.
func (r *ModuleRepo) Choices(ctx context.Context) (map[settingsDomain.Module]bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []moduleModel
	if err := tx.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("moduleRepo.Choices: %w", err)
	}
	out := make(map[settingsDomain.Module]bool, len(rows))
	for _, m := range rows {
		if id, err := settingsDomain.ParseModule(m.Module); err == nil {
			out[id] = m.Enabled
		}
	}
	return out, nil
}

func (r *ModuleRepo) SetChoice(ctx context.Context, id settingsDomain.Module, enabled bool, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := moduleModel{TenantID: tenant.IDFromContext(ctx), Module: string(id), Enabled: enabled, UpdatedAt: at}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "module"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "updated_at"}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("moduleRepo.SetChoice: %w", err)
	}
	return nil
}
