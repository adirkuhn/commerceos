package repositories

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var _ workflows.RuleSettingsRepository = (*OrderRuleRepo)(nil)

type orderRuleSettingsModel struct {
	TenantID   string    `gorm:"column:tenant_id;primaryKey"`
	WalkInName string    `gorm:"column:walk_in_name"`
	UpdatedAt  time.Time `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (orderRuleSettingsModel) TableName() string { return "order_rule_settings" }

// RuleSettings reads the shop's order rule settings: the zero settings
// when never saved.
func (r *OrderRuleRepo) RuleSettings(ctx context.Context) (workflows.RuleSettings, error) {
	var out workflows.RuleSettings
	tx, err := r.tx(ctx)
	if err != nil {
		return out, err
	}
	var rows []orderRuleSettingsModel
	if err := tx.Limit(1).Find(&rows).Error; err != nil {
		return out, fmt.Errorf("orderRuleRepo.RuleSettings: %w", err)
	}
	if len(rows) == 1 {
		out.WalkInName = rows[0].WalkInName
	}
	return out, nil
}

// SaveRuleSettings replaces the shop's order rule settings.
func (r *OrderRuleRepo) SaveRuleSettings(ctx context.Context, s workflows.RuleSettings) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	row := orderRuleSettingsModel{TenantID: tenantID, WalkInName: s.WalkInName, UpdatedAt: time.Now().UTC()}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"walk_in_name", "updated_at"})}).Create(&row).Error; err != nil {
		return fmt.Errorf("orderRuleRepo.SaveRuleSettings: %w", err)
	}
	return nil
}
