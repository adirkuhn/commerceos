package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// RefundsToPayRepo implements omsDomain.RefundsToPayRepository: open
// refunds with their order, customer, sales channel and the shop the
// order came from, in one query (no per-row lookups), and the counts per
// dispatch state in a second.
type RefundsToPayRepo struct{ db *gorm.DB }

var _ omsDomain.RefundsToPayRepository = (*RefundsToPayRepo)(nil)

func NewRefundsToPayRepo(db *gorm.DB) *RefundsToPayRepo { return &RefundsToPayRepo{db: db} }

// refundDispatchSQL is SalesOrderRefund.Dispatch for an open refund: a
// dispatch state left from before (paid, dismissed, none) reads as check
// by hand.
const refundDispatchSQL = `CASE WHEN r.dispatch_state IN ('paid_automatically', 'paid_by_hand', 'not_needed', '') THEN 'check_by_hand' ELSE r.dispatch_state END`

type refundToPayRow struct {
	// A named, exported field: GORM skips an unexported embedded struct,
	// which left every refund column unread.
	Refund          salesOrderRefundModel `gorm:"embedded"`
	OrderNumber     string                `gorm:"column:order_number"`
	OrderedAt       time.Time             `gorm:"column:ordered_at"`
	CustomerID      *string               `gorm:"column:customer_id"`
	CustomerName    string                `gorm:"column:customer_name"`
	PaymentMethod   string                `gorm:"column:payment_method"`
	SalesChannelID  *string               `gorm:"column:sales_channel_id"`
	SalesChannel    string                `gorm:"column:sales_channel"`
	Origin          string                `gorm:"column:origin"`
	ExternalOrderID string                `gorm:"column:external_order_id"`
	StoreURL        string                `gorm:"column:store_url"`
}

type refundStateCount struct {
	State string `gorm:"column:state"`
	Count int64  `gorm:"column:count"`
}

// refundsToPayWhere is the filter without the states: the counts per
// state are read with it.
func refundsToPayWhere(ctx context.Context, f omsDomain.RefundsToPayFilter) (string, []any) {
	where := []string{"r.state = 'open'"}
	var args []any
	// RLS holds it already; said here too, as ownTenant does.
	if id := tenant.IDFromContext(ctx); id != "" && !tenant.IsSuperAdmin(ctx) {
		where = append(where, "r.tenant_id = ?")
		args = append(args, id)
	}
	if f.Route != nil {
		route := *f.Route
		if route == omsDomain.RouteNone {
			route = ""
		}
		where = append(where, "r.route = ?")
		args = append(args, route)
	}
	if f.SalesChannelID != nil {
		where = append(where, "o.sales_channel_id = ?")
		args = append(args, *f.SalesChannelID)
	}
	return strings.Join(where, " AND "), args
}

func (r *RefundsToPayRepo) ListToPay(ctx context.Context, f omsDomain.RefundsToPayFilter) (omsDomain.RefundsToPayPage, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return omsDomain.RefundsToPayPage{}, errors.New("refundsToPayRepo: operation called outside a transaction")
	}
	tx = tx.WithContext(ctx)
	where, args := refundsToPayWhere(ctx, f)

	var counts []refundStateCount
	if err := tx.Raw(`SELECT `+refundDispatchSQL+` AS state, count(*) AS count
		FROM sales_order_refunds r JOIN sales_orders o ON o.id = r.sales_order_id
		WHERE `+where+` GROUP BY 1`, args...).Scan(&counts).Error; err != nil {
		return omsDomain.RefundsToPayPage{}, fmt.Errorf("refundsToPayRepo.ListToPay counts: %w", err)
	}
	page := omsDomain.RefundsToPayPage{ByState: map[omsDomain.DispatchState]int64{}, Refunds: []omsDomain.RefundToPay{}}
	for _, s := range omsDomain.OpenDispatchStates() {
		page.ByState[s] = 0
	}
	wanted := map[omsDomain.DispatchState]bool{}
	for _, s := range f.States {
		wanted[s] = true
	}
	for _, c := range counts {
		page.ByState[omsDomain.DispatchState(c.State)] += c.Count
		if len(wanted) == 0 || wanted[omsDomain.DispatchState(c.State)] {
			page.Total += c.Count
		}
	}
	if page.Total == 0 {
		return page, nil
	}

	if len(f.States) > 0 {
		states := make([]string, len(f.States))
		for i, s := range f.States {
			states[i] = string(s)
		}
		where += " AND " + refundDispatchSQL + " IN ?"
		args = append(args, states)
	}
	args = append(args, f.PerPage, (f.Page-1)*f.PerPage)
	var rows []refundToPayRow
	if err := tx.Raw(`SELECT r.*,
			o.number AS order_number, o.occurred_at AS ordered_at, o.customer_id,
			COALESCE(NULLIF(btrim(o.billing_first_name || ' ' || o.billing_last_name), ''), o.billing_company, '') AS customer_name,
			COALESCE(NULLIF(o.payment_method_title, ''), o.payment_method, '') AS payment_method,
			o.sales_channel_id, COALESCE(sc.name, '') AS sales_channel,
			COALESCE(so.origin, '') AS origin, COALESCE(so.external_order_id, '') AS external_order_id,
			COALESCE(ic.store_url, '') AS store_url
		FROM sales_order_refunds r
		JOIN sales_orders o ON o.id = r.sales_order_id
		LEFT JOIN sales_channels sc ON sc.id = o.sales_channel_id
		LEFT JOIN sales_order_origins so ON so.sales_order_id = o.id
		LEFT JOIN integration_connections ic ON ic.id = so.connection_id
		WHERE `+where+`
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT ? OFFSET ?`, args...).Scan(&rows).Error; err != nil {
		return omsDomain.RefundsToPayPage{}, fmt.Errorf("refundsToPayRepo.ListToPay: %w", err)
	}
	for _, row := range rows {
		item := omsDomain.RefundToPay{
			Refund: row.Refund.toDomain(), OrderNumber: row.OrderNumber, OrderedAt: row.OrderedAt,
			CustomerID: row.CustomerID, CustomerName: row.CustomerName, PaymentMethod: row.PaymentMethod,
			SalesChannelID: row.SalesChannelID, SalesChannel: row.SalesChannel, Origin: row.Origin, ExternalOrderID: row.ExternalOrderID,
		}
		if row.Origin == omsDomain.RefundRouteWooCommerce {
			item.ShopOrderURL = omsDomain.WooAdminOrderURL(row.StoreURL, row.ExternalOrderID)
		}
		page.Refunds = append(page.Refunds, item)
	}
	return page, nil
}
