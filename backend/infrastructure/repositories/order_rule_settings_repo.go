package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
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

type orderRulePaymentAccountModel struct {
	TenantID      string `gorm:"column:tenant_id"`
	PaymentMethod string `gorm:"column:payment_method"`
	AccountID     string `gorm:"column:account_id"`
}

func (orderRulePaymentAccountModel) TableName() string { return "order_rule_payment_accounts" }

// RuleSettings reads the shop's order rule settings: the zero settings
// when never saved.
func (r *OrderRuleRepo) RuleSettings(ctx context.Context) (workflows.RuleSettings, error) {
	out := workflows.RuleSettings{PaymentAccounts: []workflows.PaymentAccount{}}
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
	var accounts []orderRulePaymentAccountModel
	if err := tx.Order("lower(payment_method)").Find(&accounts).Error; err != nil {
		return out, fmt.Errorf("orderRuleRepo.RuleSettings: %w", err)
	}
	for _, a := range accounts {
		out.PaymentAccounts = append(out.PaymentAccounts, workflows.PaymentAccount{PaymentMethod: a.PaymentMethod, AccountID: a.AccountID})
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
	if err := tx.Where("tenant_id = ?", tenantID).Delete(&orderRulePaymentAccountModel{}).Error; err != nil {
		return fmt.Errorf("orderRuleRepo.SaveRuleSettings: %w", err)
	}
	if len(s.PaymentAccounts) == 0 {
		return nil
	}
	rows := make([]orderRulePaymentAccountModel, len(s.PaymentAccounts))
	for i, a := range s.PaymentAccounts {
		rows[i] = orderRulePaymentAccountModel{TenantID: tenantID, PaymentMethod: a.PaymentMethod, AccountID: a.AccountID}
	}
	if err := tx.Create(&rows).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "22P02") {
			return workflows.ErrRulePaymentAccountNotFound
		}
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return workflows.ErrRulePaymentMethodTwice
		}
		return fmt.Errorf("orderRuleRepo.SaveRuleSettings: %w", err)
	}
	return nil
}

// PaymentBookingFor is the financial account orders paid by method are
// paid into, with its ledger account: one indexed lookup.
func (r *OrderRuleRepo) PaymentBookingFor(ctx context.Context, method string) (*workflows.PaymentBooking, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		AccountID       string  `gorm:"column:account_id"`
		LedgerAccountID *string `gorm:"column:ledger_account_id"`
	}
	err = tx.Raw(`SELECT m.account_id, a.ledger_account_id
		FROM order_rule_payment_accounts m
		JOIN financial_accounts a ON a.tenant_id = m.tenant_id AND a.id = m.account_id
		WHERE m.tenant_id = ? AND lower(m.payment_method) = lower(btrim(?))`, tenant.IDFromContext(ctx), method).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("orderRuleRepo.PaymentBookingFor: %w", err)
	}
	if len(rows) == 0 {
		return nil, workflows.ErrRuleNoPaymentAccount
	}
	return &workflows.PaymentBooking{AccountID: rows[0].AccountID, LedgerAccountID: rows[0].LedgerAccountID}, nil
}
