package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

var _ paymentmethods.Repository = (*PaymentMethodRepo)(nil)

// PaymentMethodRepo stores the shop's payment methods (payment_methods).
type PaymentMethodRepo struct{ db *gorm.DB }

func NewPaymentMethodRepo(db *gorm.DB) *PaymentMethodRepo { return &PaymentMethodRepo{db: db} }

func (r *PaymentMethodRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("paymentMethodRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

type paymentMethodRow struct {
	Channel           string  `gorm:"column:channel"`
	Code              string  `gorm:"column:code"`
	Name              string  `gorm:"column:name"`
	Kind              string  `gorm:"column:kind"`
	AccountID         *string `gorm:"column:account_id"`
	NotPaidAtCheckout bool    `gorm:"column:not_paid_at_checkout"`
}

// Methods are those the shop set, by channel and code.
func (r *PaymentMethodRepo) Methods(ctx context.Context) ([]paymentmethods.Method, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []paymentMethodRow
	err = tx.Raw(`SELECT channel, code, name, kind, account_id, not_paid_at_checkout FROM payment_methods
		WHERE tenant_id = ? ORDER BY channel, lower(code)`, tenant.IDFromContext(ctx)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("paymentMethodRepo.Methods: %w", err)
	}
	out := make([]paymentmethods.Method, len(rows))
	for i, m := range rows {
		out[i] = paymentmethods.Method{Channel: m.Channel, Code: m.Code, Name: m.Name, Kind: paymentmethods.Kind(m.Kind),
			AccountID: m.AccountID, NotPaidAtCheckout: m.NotPaidAtCheckout}
	}
	return out, nil
}

// Seen are the methods the shop's orders carry, per channel and code in
// any case: how many orders, and the code and title of the last one. The
// orders that carry no method count as code "". One pass over the shop's
// orders.
func (r *PaymentMethodRepo) Seen(ctx context.Context) ([]paymentmethods.Seen, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Channel  string    `gorm:"column:channel"`
		Code     string    `gorm:"column:code"`
		Title    string    `gorm:"column:title"`
		Orders   int       `gorm:"column:orders"`
		LastSeen time.Time `gorm:"column:last_seen"`
	}
	// The last order's code and title ride on a fixed-width timestamp in
	// one max over an array: a hash aggregate, no sort of the orders.
	err = tx.Raw(`SELECT channel, last[2] AS code, last[3] AS title, orders, last_seen FROM (
			SELECT o.origin AS channel, count(*) AS orders, max(so.occurred_at) AS last_seen,
				max(ARRAY[to_char(so.occurred_at AT TIME ZONE 'UTC', 'YYYYMMDDHH24MISSUS'), so.payment_method, COALESCE(so.payment_method_title, '')]) AS last
			FROM sales_orders so
			JOIN sales_order_origins o ON o.tenant_id = so.tenant_id AND o.sales_order_id = so.id
			WHERE so.tenant_id = ?
			GROUP BY o.origin, lower(so.payment_method)) seen
		ORDER BY channel, lower(last[2])`, tenant.IDFromContext(ctx)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("paymentMethodRepo.Seen: %w", err)
	}
	out := make([]paymentmethods.Seen, len(rows))
	for i, s := range rows {
		out[i] = paymentmethods.Seen{Channel: s.Channel, Code: s.Code, Title: s.Title, Orders: s.Orders, LastSeen: s.LastSeen.UTC()}
	}
	return out, nil
}

// Recent are the last n orders of channel paid by code, newest first. The
// order by the method (one value here) keeps the planner on
// sales_orders_payment_method_idx: read from the newest, only that
// method's orders, even when none is of channel.
func (r *PaymentMethodRepo) Recent(ctx context.Context, channel, code string, n int) ([]paymentmethods.RecentOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string    `gorm:"column:id"`
		Number     string    `gorm:"column:number"`
		OccurredAt time.Time `gorm:"column:occurred_at"`
		Total      int64     `gorm:"column:total_minor_units"`
		Currency   string    `gorm:"column:currency_code"`
	}
	err = tx.Raw(`SELECT so.id, so.number, so.occurred_at, so.total_minor_units, so.currency_code
		FROM sales_orders so
		JOIN sales_order_origins o ON o.tenant_id = so.tenant_id AND o.sales_order_id = so.id
		WHERE so.tenant_id = ? AND lower(so.payment_method) = lower(btrim(?)) AND o.origin = ?
		ORDER BY lower(so.payment_method), so.occurred_at DESC, so.id DESC LIMIT ?`, tenant.IDFromContext(ctx), code, strings.TrimSpace(channel), n).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("paymentMethodRepo.Recent: %w", err)
	}
	out := make([]paymentmethods.RecentOrder, len(rows))
	for i, o := range rows {
		out[i] = paymentmethods.RecentOrder{ID: o.ID, Number: o.Number, OccurredAt: o.OccurredAt.UTC(), TotalMinor: o.Total, Currency: o.Currency}
	}
	return out, nil
}

// Accounts are the shop's financial accounts with the code of the ledger
// account each is booked on.
func (r *PaymentMethodRepo) Accounts(ctx context.Context) ([]paymentmethods.Account, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string  `gorm:"column:id"`
		Name       string  `gorm:"column:name"`
		Kind       string  `gorm:"column:kind"`
		Provider   string  `gorm:"column:provider"`
		Active     bool    `gorm:"column:active"`
		LedgerCode *string `gorm:"column:ledger_code"`
	}
	err = tx.Raw(`SELECT fa.id, fa.name, fa.kind, fa.provider, fa.active, la.code AS ledger_code
		FROM financial_accounts fa
		LEFT JOIN ledger_accounts la ON la.tenant_id = fa.tenant_id AND la.id = fa.ledger_account_id
		WHERE fa.tenant_id = ? ORDER BY lower(fa.name), fa.id`, tenant.IDFromContext(ctx)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("paymentMethodRepo.Accounts: %w", err)
	}
	out := make([]paymentmethods.Account, len(rows))
	for i, a := range rows {
		out[i] = paymentmethods.Account{ID: a.ID, Name: a.Name, Kind: a.Kind, Provider: a.Provider, Active: a.Active, LedgerCode: a.LedgerCode}
	}
	return out, nil
}

// Save adds or replaces each method by its channel and code in any case,
// in one statement; the code keeps the case it was first saved with.
func (r *PaymentMethodRepo) Save(ctx context.Context, methods []paymentmethods.Method) error {
	if len(methods) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	now := time.Now().UTC()
	values := make([]string, len(methods))
	args := make([]any, 0, len(methods)*8)
	for i, m := range methods {
		values[i] = "(?::uuid, ?, ?, ?, ?, ?::uuid, ?, ?)"
		args = append(args, tenantID, m.Channel, m.Code, m.Name, string(m.Kind), m.AccountID, m.NotPaidAtCheckout, now)
	}
	err = tx.Exec(`INSERT INTO payment_methods (tenant_id, channel, code, name, kind, account_id, not_paid_at_checkout, updated_at)
		VALUES `+strings.Join(values, ", ")+`
		ON CONFLICT (tenant_id, channel, lower(code)) DO UPDATE SET name = EXCLUDED.name, kind = EXCLUDED.kind,
			account_id = EXCLUDED.account_id, not_paid_at_checkout = EXCLUDED.not_paid_at_checkout, updated_at = EXCLUDED.updated_at`, args...).Error
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "22P02") {
			return paymentmethods.ErrAccountNotFound
		}
		if errors.As(err, &pgErr) && pgErr.Code == "21000" {
			return paymentmethods.ErrTwice
		}
		return fmt.Errorf("paymentMethodRepo.Save: %w", err)
	}
	return nil
}

// Remove forgets each method by its channel and code in any case, in one
// statement.
func (r *PaymentMethodRepo) Remove(ctx context.Context, methods []paymentmethods.Method) error {
	if len(methods) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	values := make([]string, len(methods))
	args := []any{tenant.IDFromContext(ctx)}
	for i, m := range methods {
		values[i] = "(?, lower(btrim(?)))"
		args = append(args, strings.TrimSpace(m.Channel), m.Code)
	}
	err = tx.Exec(`DELETE FROM payment_methods WHERE tenant_id = ? AND (channel, lower(code)) IN (`+strings.Join(values, ", ")+`)`, args...).Error
	if err != nil {
		return fmt.Errorf("paymentMethodRepo.Remove: %w", err)
	}
	return nil
}

// MethodFor is the method of code in channel as the shop set it; nil when
// not set. One indexed lookup.
func (r *PaymentMethodRepo) MethodFor(ctx context.Context, channel, code string) (*paymentmethods.Method, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []paymentMethodRow
	err = tx.Raw(`SELECT channel, code, name, kind, account_id, not_paid_at_checkout FROM payment_methods
		WHERE tenant_id = ? AND channel = ? AND lower(code) = lower(btrim(?))`,
		tenant.IDFromContext(ctx), strings.TrimSpace(channel), code).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("paymentMethodRepo.MethodFor: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	m := rows[0]
	return &paymentmethods.Method{Channel: m.Channel, Code: m.Code, Name: m.Name, Kind: paymentmethods.Kind(m.Kind),
		AccountID: m.AccountID, NotPaidAtCheckout: m.NotPaidAtCheckout}, nil
}

// BookingFor is where orders of channel paid by code are booked: one
// indexed lookup.
func (r *PaymentMethodRepo) BookingFor(ctx context.Context, channel, code string) (paymentmethods.Booking, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return paymentmethods.Booking{}, err
	}
	var rows []struct {
		Name              string  `gorm:"column:name"`
		AccountID         *string `gorm:"column:account_id"`
		LedgerAccountID   *string `gorm:"column:ledger_account_id"`
		NotPaidAtCheckout bool    `gorm:"column:not_paid_at_checkout"`
	}
	err = tx.Raw(`SELECT p.name, p.account_id, a.ledger_account_id, p.not_paid_at_checkout
		FROM payment_methods p
		LEFT JOIN financial_accounts a ON a.tenant_id = p.tenant_id AND a.id = p.account_id
		WHERE p.tenant_id = ? AND p.channel = ? AND lower(p.code) = lower(btrim(?))`,
		tenant.IDFromContext(ctx), strings.TrimSpace(channel), code).Scan(&rows).Error
	if err != nil {
		return paymentmethods.Booking{}, fmt.Errorf("paymentMethodRepo.BookingFor: %w", err)
	}
	switch {
	case len(rows) == 0:
		return paymentmethods.Booking{}, paymentmethods.ErrNoAccount
	case rows[0].NotPaidAtCheckout:
		return paymentmethods.Booking{Name: rows[0].Name, NotPaidAtCheckout: true}, nil
	case rows[0].AccountID == nil:
		return paymentmethods.Booking{Name: rows[0].Name}, paymentmethods.ErrNoAccount
	}
	return paymentmethods.Booking{Name: rows[0].Name, AccountID: *rows[0].AccountID, LedgerAccountID: rows[0].LedgerAccountID}, nil
}
