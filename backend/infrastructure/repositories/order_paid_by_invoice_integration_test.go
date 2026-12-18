//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An order waiting for its payment is paid when its invoice is paid in
// full, once, and opened again when that payment is deleted.
func TestOrderPaidByInvoice_followsTheInvoicesPayments(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	var orderID, invoiceID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, status, warehouse_id, currency_code,
			occurred_at, created_at, updated_at) VALUES (?, 'manual', 'm-1', '1001', 'awaiting_payment', ?, 'EUR', now(), now(), now()) RETURNING id`,
			tenantID, warehouseID).Scan(&orderID).Error)
		return tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, sales_order_id)
			VALUES (?, 'EUR', 'issued', '2026-0001', '2026-12-01', '2026-12-15', ?) RETURNING id`, tenantID, orderID).Scan(&invoiceID).Error
	}))

	orders := repositories.NewSalesOrderRepo(gdb)
	activities := repositories.NewSalesOrderActivityRepo(gdb)
	sync := appoms.NewInvoicePaymentSyncUseCase(gdb, repositories.NewInvoiceRepo(gdb),
		appoms.NewSalesOrderPaymentUseCase(gdb, orders, omshandler.NewUpdateSalesOrderUseCase(gdb), activities, repositories.NewOutboxRepository(gdb)))
	read := func() (omsDomain.SalesOrder, []omsDomain.SalesOrderActivity) {
		var o *omsDomain.SalesOrder
		var log []omsDomain.SalesOrderActivity
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var err error
			if o, err = orders.FindByID(ctx, orderID); err != nil {
				return err
			}
			log, err = activities.ListBySalesOrder(ctx, orderID)
			return err
		}))
		return *o, log
	}

	require.NoError(t, sync.PaymentRecorded(ctx, invoiceID, 600), "part payment")
	o, log := read()
	assert.Equal(t, omsDomain.SalesOrderStatusAwaitingPayment, o.Status)
	assert.Empty(t, log)

	require.NoError(t, sync.PaymentRecorded(ctx, invoiceID, 0))
	require.NoError(t, sync.PaymentRecorded(ctx, invoiceID, 0), "a second full payment changes nothing")
	o, log = read()
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, o.Status)
	assert.NotNil(t, o.DatePaid)
	require.Len(t, log, 1)
	assert.Equal(t, omsDomain.ActivityTypePaidByInvoice, log[0].ActivityType)
	assert.Equal(t, "Paid through invoice 2026-0001", log[0].Summary)

	require.NoError(t, sync.PaymentDeleted(ctx, invoiceID, 1210))
	o, log = read()
	assert.Equal(t, omsDomain.SalesOrderStatusAwaitingPayment, o.Status)
	assert.Nil(t, o.DatePaid)
	require.Len(t, log, 2)
	assert.Equal(t, omsDomain.ActivityTypeUnpaidByInvoice, log[0].ActivityType)

	var statusEvents int64
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT count(*) FROM outbox_messages WHERE subject = 'oms.sales_order.status_changed' AND payload->>'sales_order_id' = ?`, orderID).Scan(&statusEvents).Error
	}))
	assert.EqualValues(t, 2, statusEvents, "paid, then open again: channels and rules hear both")
}
