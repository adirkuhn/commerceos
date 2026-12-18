package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// OrderRuleRepo stores workflows.OrderRule in order_invoice_rules.
type OrderRuleRepo struct{ db *gorm.DB }

func NewOrderRuleRepo(db *gorm.DB) *OrderRuleRepo { return &OrderRuleRepo{db: db} }

var _ workflows.RuleRepository = (*OrderRuleRepo)(nil)

type orderRuleModel struct {
	ID             string     `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID       string     `gorm:"column:tenant_id"`
	WorkflowID     string     `gorm:"column:workflow_id"`
	Name           string     `gorm:"column:name"`
	Enabled        bool       `gorm:"column:enabled"`
	Sources        textArray  `gorm:"column:sources;type:text[]"`
	PaymentMethods textArray  `gorm:"column:payment_methods;type:text[]"`
	PaymentKinds   textArray  `gorm:"column:payment_kinds;type:text[]"`
	PaidAtCheckout bool       `gorm:"column:paid_at_checkout"`
	TriggerStatus  string     `gorm:"column:trigger_status"`
	Action         string     `gorm:"column:action"`
	SendEmail      bool       `gorm:"column:send_email"`
	Settle         bool       `gorm:"column:settle"`
	HoldZeroVAT    bool       `gorm:"column:hold_zero_vat"`
	ActiveFrom     *time.Time `gorm:"column:active_from;type:date"`
	CreatedAt      time.Time  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt      time.Time  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (orderRuleModel) TableName() string { return "order_invoice_rules" }

func (r *OrderRuleRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("orderRuleRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *OrderRuleRepo) ListRules(ctx context.Context, workflowID string) ([]workflows.OrderRule, error) {
	return r.list(ctx, "ListRules", func(q *gorm.DB) *gorm.DB {
		if workflowID == "" {
			return q
		}
		return q.Where("workflow_id = ?", workflowID)
	})
}

func (r *OrderRuleRepo) EnabledRules(ctx context.Context) ([]workflows.OrderRule, error) {
	return r.list(ctx, "EnabledRules", func(q *gorm.DB) *gorm.DB { return q.Where("enabled") })
}

func (r *OrderRuleRepo) list(ctx context.Context, op string, where func(*gorm.DB) *gorm.DB) ([]workflows.OrderRule, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []orderRuleModel
	if err := where(tx).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("orderRuleRepo.%s: %w", op, err)
	}
	out := make([]workflows.OrderRule, len(rows))
	for i, m := range rows {
		out[i] = toOrderRule(m)
	}
	if err := r.withAccounts(tx, out); err != nil {
		return nil, fmt.Errorf("orderRuleRepo.%s: %w", op, err)
	}
	return out, nil
}

type orderRuleAccountModel struct {
	TenantID  string `gorm:"column:tenant_id"`
	RuleID    string `gorm:"column:rule_id"`
	AccountID string `gorm:"column:account_id"`
}

func (orderRuleAccountModel) TableName() string { return "order_invoice_rule_accounts" }

// withAccounts fills in the accounts each rule picks, in one query.
func (r *OrderRuleRepo) withAccounts(tx *gorm.DB, rules []workflows.OrderRule) error {
	if len(rules) == 0 {
		return nil
	}
	ids := make([]string, len(rules))
	for i, rule := range rules {
		ids[i] = rule.ID
	}
	var rows []orderRuleAccountModel
	if err := tx.Where("rule_id IN ?", ids).Order("account_id").Find(&rows).Error; err != nil {
		return err
	}
	of := map[string][]string{}
	for _, a := range rows {
		of[a.RuleID] = append(of[a.RuleID], a.AccountID)
	}
	for i := range rules {
		rules[i].PaymentAccounts = of[rules[i].ID]
		if rules[i].PaymentAccounts == nil {
			rules[i].PaymentAccounts = []string{}
		}
	}
	return nil
}

// saveAccounts replaces the accounts a rule picks.
func (r *OrderRuleRepo) saveAccounts(tx *gorm.DB, rule workflows.OrderRule) error {
	if err := tx.Where("rule_id = ?", rule.ID).Delete(&orderRuleAccountModel{}).Error; err != nil {
		return err
	}
	if len(rule.PaymentAccounts) == 0 {
		return nil
	}
	rows := make([]orderRuleAccountModel, len(rule.PaymentAccounts))
	for i, a := range rule.PaymentAccounts {
		rows[i] = orderRuleAccountModel{TenantID: rule.TenantID, RuleID: rule.ID, AccountID: a}
	}
	return tx.Create(&rows).Error
}

func (r *OrderRuleRepo) GetRule(ctx context.Context, id string) (*workflows.OrderRule, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m orderRuleModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, workflows.ErrRuleNotFound
		}
		return nil, fmt.Errorf("orderRuleRepo.GetRule: %w", err)
	}
	rules := []workflows.OrderRule{toOrderRule(m)}
	if err := r.withAccounts(tx, rules); err != nil {
		return nil, fmt.Errorf("orderRuleRepo.GetRule: %w", err)
	}
	return &rules[0], nil
}

func (r *OrderRuleRepo) CreateRule(ctx context.Context, rule *workflows.OrderRule) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := fromOrderRule(*rule)
	m.ID = ""
	if err := tx.Create(&m).Error; err != nil {
		return orderRuleWriteErr("CreateRule", err)
	}
	rule.ID = m.ID
	if err := r.saveAccounts(tx, *rule); err != nil {
		return orderRuleWriteErr("CreateRule", err)
	}
	return nil
}

func (r *OrderRuleRepo) UpdateRule(ctx context.Context, rule *workflows.OrderRule) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := fromOrderRule(*rule)
	res := tx.Model(&orderRuleModel{}).Where("id = ?", rule.ID).Updates(map[string]any{
		"name": m.Name, "enabled": m.Enabled, "sources": m.Sources, "payment_methods": m.PaymentMethods,
		"payment_kinds": m.PaymentKinds, "paid_at_checkout": m.PaidAtCheckout,
		"trigger_status": m.TriggerStatus, "action": m.Action, "send_email": m.SendEmail,
		"settle": m.Settle, "hold_zero_vat": m.HoldZeroVAT, "active_from": m.ActiveFrom, "updated_at": m.UpdatedAt,
	})
	if res.Error != nil {
		return orderRuleWriteErr("UpdateRule", res.Error)
	}
	if res.RowsAffected == 0 {
		return workflows.ErrRuleNotFound
	}
	if err := r.saveAccounts(tx, *rule); err != nil {
		return orderRuleWriteErr("UpdateRule", err)
	}
	return nil
}

func (r *OrderRuleRepo) DeleteRule(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&orderRuleModel{})
	if res.Error != nil {
		return fmt.Errorf("orderRuleRepo.DeleteRule: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return workflows.ErrRuleNotFound
	}
	return nil
}

// PaymentMethods is every payment method the shop's orders carry, by code,
// with the title most recently seen for it: what a rule can pick from.
func (r *OrderRuleRepo) PaymentMethods(ctx context.Context) ([]workflows.PaymentMethod, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Code  string `gorm:"column:code"`
		Title string `gorm:"column:title"`
	}
	err = tx.Raw(`SELECT DISTINCT ON (payment_method) payment_method AS code, COALESCE(payment_method_title, '') AS title
		FROM sales_orders WHERE payment_method <> ''
		ORDER BY payment_method, created_at DESC`).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("orderRuleRepo.PaymentMethods: %w", err)
	}
	out := make([]workflows.PaymentMethod, len(rows))
	for i, r := range rows {
		out[i] = workflows.PaymentMethod{Code: r.Code, Title: r.Title}
	}
	return out, nil
}

func orderRuleWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "order_invoice_rules_tenant_id_name_key" {
		return workflows.ErrRuleNameTaken
	}
	if errors.As(err, &pgErr) && (pgErr.Code == "23503" && pgErr.TableName == "order_invoice_rule_accounts" || pgErr.Code == "22P02") {
		return workflows.ErrRulePaymentAccountNotFound
	}
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return workflows.ErrNotFound
	}
	return fmt.Errorf("orderRuleRepo.%s: %w", op, err)
}

func fromOrderRule(r workflows.OrderRule) orderRuleModel {
	sources := make(textArray, len(r.Sources))
	for i, s := range r.Sources {
		sources[i] = string(s)
	}
	methods := textArray(r.PaymentMethods)
	if methods == nil {
		methods = textArray{}
	}
	kinds := textArray(r.PaymentKinds)
	if kinds == nil {
		kinds = textArray{}
	}
	return orderRuleModel{ID: r.ID, TenantID: r.TenantID, WorkflowID: r.WorkflowID, Name: r.Name, Enabled: r.Enabled,
		Sources: sources, PaymentMethods: methods, PaymentKinds: kinds, PaidAtCheckout: r.PaidAtCheckout, TriggerStatus: string(r.TriggerStatus), Action: string(r.Action),
		SendEmail: r.SendEmail, Settle: r.Settle, HoldZeroVAT: r.HoldZeroVAT, ActiveFrom: r.ActiveFrom, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func toOrderRule(m orderRuleModel) workflows.OrderRule {
	sources := make([]oms.SalesOrderSource, len(m.Sources))
	for i, s := range m.Sources {
		sources[i] = oms.SalesOrderSource(s)
	}
	methods := []string(m.PaymentMethods)
	if methods == nil {
		methods = []string{}
	}
	kinds := []string(m.PaymentKinds)
	if kinds == nil {
		kinds = []string{}
	}
	var from *time.Time
	if m.ActiveFrom != nil {
		d := time.Date(m.ActiveFrom.Year(), m.ActiveFrom.Month(), m.ActiveFrom.Day(), 0, 0, 0, 0, time.UTC)
		from = &d
	}
	return workflows.OrderRule{ID: m.ID, TenantID: m.TenantID, WorkflowID: m.WorkflowID, Name: m.Name, Enabled: m.Enabled,
		Sources: sources, PaymentMethods: methods, PaymentKinds: kinds, PaidAtCheckout: m.PaidAtCheckout, TriggerStatus: oms.SalesOrderStatus(m.TriggerStatus),
		Action: workflows.RuleAction(m.Action), SendEmail: m.SendEmail, Settle: m.Settle, HoldZeroVAT: m.HoldZeroVAT, ActiveFrom: from,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}
