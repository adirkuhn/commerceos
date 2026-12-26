package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// WooRefundMethodRepo stores how each WooCommerce payment method's refunds
// are paid back (woocommerce_refund_methods).
type WooRefundMethodRepo struct{ db *gorm.DB }

var _ omsDomain.WooRefundMethodRepository = (*WooRefundMethodRepo)(nil)

func NewWooRefundMethodRepo(db *gorm.DB) *WooRefundMethodRepo { return &WooRefundMethodRepo{db: db} }

func (r *WooRefundMethodRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("wooRefundMethodRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

type wooRefundMethodRow struct {
	PaymentMethod     string `gorm:"column:payment_method"`
	Mode              string `gorm:"column:mode"`
	MaxOrderAgeDays   *int   `gorm:"column:max_order_age_days"`
	RecheckAfterHours int    `gorm:"column:recheck_after_hours"`
}

func (row wooRefundMethodRow) toDomain() omsDomain.WooRefundMethod {
	return omsDomain.WooRefundMethod{PaymentMethod: row.PaymentMethod, Mode: omsDomain.WooRefundMode(row.Mode),
		MaxOrderAgeDays: row.MaxOrderAgeDays, RecheckAfterHours: row.RecheckAfterHours}
}

const wooRefundMethodColumns = `payment_method, mode, max_order_age_days, recheck_after_hours`

func (r *WooRefundMethodRepo) List(ctx context.Context) ([]omsDomain.WooRefundMethod, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []wooRefundMethodRow
	if err := tx.Raw(`SELECT `+wooRefundMethodColumns+` FROM woocommerce_refund_methods WHERE tenant_id = ? ORDER BY payment_method`,
		tenant.IDFromContext(ctx)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("wooRefundMethodRepo.List: %w", err)
	}
	out := make([]omsDomain.WooRefundMethod, len(rows))
	for i, row := range rows {
		out[i] = row.toDomain()
	}
	return out, nil
}

// Seen are the payment methods of the shop's orders that came from a
// WooCommerce shop, in lower case: how many orders, and the title of the
// last one. One pass over the shop's orders.
func (r *WooRefundMethodRepo) Seen(ctx context.Context) ([]omsDomain.WooRefundMethodSeen, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		PaymentMethod string `gorm:"column:payment_method"`
		Title         string `gorm:"column:title"`
		Orders        int    `gorm:"column:orders"`
	}
	// The last order's title rides on a fixed-width timestamp in one max
	// over an array: a hash aggregate, no sort of the orders.
	err = tx.Raw(`SELECT payment_method, last[2] AS title, orders FROM (
			SELECT lower(btrim(so.payment_method)) AS payment_method, count(*) AS orders,
				max(ARRAY[to_char(so.occurred_at AT TIME ZONE 'UTC', 'YYYYMMDDHH24MISSUS'), COALESCE(so.payment_method_title, '')]) AS last
			FROM sales_orders so
			JOIN sales_order_origins o ON o.tenant_id = so.tenant_id AND o.sales_order_id = so.id
			WHERE so.tenant_id = ? AND o.origin = ?
			GROUP BY lower(btrim(so.payment_method))) seen
		ORDER BY payment_method`, tenant.IDFromContext(ctx), string(integrationsDomain.OriginWooCommerce)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("wooRefundMethodRepo.Seen: %w", err)
	}
	out := make([]omsDomain.WooRefundMethodSeen, len(rows))
	for i, s := range rows {
		out[i] = omsDomain.WooRefundMethodSeen{PaymentMethod: s.PaymentMethod, Title: s.Title, Orders: s.Orders}
	}
	return out, nil
}

// Get is one method's setting, by its payment method in any case; nil
// when not saved. One primary-key lookup.
func (r *WooRefundMethodRepo) Get(ctx context.Context, paymentMethod string) (*omsDomain.WooRefundMethod, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []wooRefundMethodRow
	if err := tx.Raw(`SELECT `+wooRefundMethodColumns+` FROM woocommerce_refund_methods WHERE tenant_id = ? AND payment_method = ?`,
		tenant.IDFromContext(ctx), omsDomain.WooRefundMethodKey(paymentMethod)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("wooRefundMethodRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	m := rows[0].toDomain()
	return &m, nil
}

// Save adds or replaces each setting by its payment method, in one
// statement.
func (r *WooRefundMethodRepo) Save(ctx context.Context, methods []omsDomain.WooRefundMethod) error {
	if len(methods) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	if tenantID == "" {
		return errors.New("wooRefundMethodRepo.Save: no tenant in context")
	}
	now := time.Now().UTC()
	values := make([]string, len(methods))
	args := make([]any, 0, len(methods)*7)
	for i, m := range methods {
		values[i] = "(?::uuid, ?, ?, ?::integer, ?, ?, ?)"
		args = append(args, tenantID, omsDomain.WooRefundMethodKey(m.PaymentMethod), string(m.Mode), m.MaxOrderAgeDays, m.RecheckAfterHours, now, now)
	}
	err = tx.Exec(`INSERT INTO woocommerce_refund_methods (tenant_id, payment_method, mode, max_order_age_days, recheck_after_hours, created_at, updated_at)
		VALUES `+strings.Join(values, ", ")+`
		ON CONFLICT (tenant_id, payment_method) DO UPDATE SET mode = EXCLUDED.mode, max_order_age_days = EXCLUDED.max_order_age_days,
			recheck_after_hours = EXCLUDED.recheck_after_hours, updated_at = EXCLUDED.updated_at`, args...).Error
	if err != nil {
		return fmt.Errorf("wooRefundMethodRepo.Save: %w", err)
	}
	return nil
}
