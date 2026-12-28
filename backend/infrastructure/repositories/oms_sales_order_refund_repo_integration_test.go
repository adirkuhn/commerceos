//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// seedRefundOrder is an order with one 3-unit line, for refunds.
func seedRefundOrder(t *testing.T, db *gorm.DB, ctx context.Context) (orderID, lineItemID string) {
	t.Helper()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	return seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
}

// seedRefundOrderWith is seedRefundOrder for a SKU and warehouse seeded
// already (a tenant's second order).
func seedRefundOrderWith(t *testing.T, db *gorm.DB, ctx context.Context, skuID, warehouseID string) (orderID, lineItemID string) {
	t.Helper()
	orderID = seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		li := &omsDomain.SalesOrderLineItem{
			TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, SKUID: &skuID, Name: "Product B", Quantity: 3,
			PriceMinorUnits: 500, SubtotalMinorUnits: 1500, TotalMinorUnits: 1500,
		}
		if err := repositories.NewSalesOrderLineItemRepo(db).Create(ctx, li); err != nil {
			return err
		}
		lineItemID = li.ID
		return nil
	})
	require.NoError(t, err)
	return orderID, lineItemID
}

func createRefund(t *testing.T, db *gorm.DB, ctx context.Context, r omsDomain.SalesOrderRefund) (omsDomain.SalesOrderRefund, bool) {
	t.Helper()
	var created bool
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		r.TenantID = tenant.IDFromContext(ctx)
		var err error
		created, err = repositories.NewSalesOrderRefundRepo(db).Create(ctx, &r)
		return err
	})
	require.NoError(t, err)
	return r, created
}

func listRefunds(t *testing.T, db *gorm.DB, ctx context.Context, orderID string) omsDomain.SalesOrderRefunds {
	t.Helper()
	var out omsDomain.SalesOrderRefunds
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		out, err = repositories.NewSalesOrderRefundRepo(db).ListBySalesOrder(ctx, orderID)
		return err
	})
	require.NoError(t, err)
	return out
}

func TestSalesOrderRefundRepo_Integration_CreateListAndMarkPaid(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	change := uuid.NewString()

	first, created := createRefund(t, db, ctx, omsDomain.SalesOrderRefund{
		SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: 545,
		CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, Reason: "out of stock", SourceChangeID: &change,
	})
	require.True(t, created)
	require.NotEmpty(t, first.ID)
	second, created := createRefund(t, db, ctx, omsDomain.SalesOrderRefund{
		SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR",
	})
	require.True(t, created, "a refund without a source change is always new")

	got := listRefunds(t, db, ctx, orderID)
	require.Len(t, got, 2)
	assert.Equal(t, first.ID, got[0].ID)
	assert.Equal(t, omsDomain.RefundStateOpen, got[0].State)
	assert.Equal(t, "out of stock", got[0].Reason)
	assert.Equal(t, lineID, *got[0].LineItemID)
	assert.Equal(t, int64(1090), got.OpenMinorUnits())

	repo := repositories.NewSalesOrderRefundRepo(db)
	var byID *omsDomain.SalesOrderRefund
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		byID, err = repo.FindByID(ctx, first.ID)
		return err
	}))
	assert.Equal(t, orderID, byID.SalesOrderID)
	assert.Equal(t, "out of stock", byID.Reason)
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		r, err := repo.FindForUpdate(ctx, orderID, second.ID)
		if err != nil {
			return err
		}
		r.MarkPaid(omsDomain.RefundPayment{PaidOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Reference: "re_1"})
		return repo.SavePayment(ctx, *r)
	})
	require.NoError(t, err)

	got = listRefunds(t, db, ctx, orderID)
	assert.Equal(t, omsDomain.RefundStatePaid, got[1].State)
	assert.Equal(t, "2026-12-20", got[1].PaidOn.Format(time.DateOnly))
	assert.Equal(t, "re_1", got[1].Reference)

	var open map[string]int64
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		open, err = repo.OpenMinorUnitsBySalesOrder(ctx, []string{orderID, uuid.NewString()})
		return err
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{orderID: 545}, open)
}

func TestSalesOrderRefundRepo_Integration_SameSourceChangeMakesOneRefund(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	change := uuid.NewString()
	refund := omsDomain.SalesOrderRefund{
		SalesOrderID: orderID, LineItemID: &lineID, Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR", SourceChangeID: &change,
	}

	_, created := createRefund(t, db, ctx, refund)
	require.True(t, created)
	_, created = createRefund(t, db, ctx, refund)
	assert.False(t, created, "replaying the change makes no second refund")
	assert.Len(t, listRefunds(t, db, ctx, orderID), 1)
}

func TestSalesOrderRefundRepo_Integration_FindForUpdateOnlyOnItsOrder(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orderID, lineID := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	otherOrder, _ := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	r, _ := createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: orderID, LineItemID: &lineID, Quantity: 1, AmountMinorUnits: 1, CurrencyCode: "EUR"})

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		_, err := repositories.NewSalesOrderRefundRepo(db).FindForUpdate(ctx, otherOrder, r.ID)
		return err
	})
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderRefundNotFound)
}

func TestSalesOrderRefundRepo_Integration_DeletingTheLineKeepsTheRefund(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR"})

	require.NoError(t, db.Exec(`DELETE FROM sales_order_line_items WHERE id = ?`, lineID).Error)

	got := listRefunds(t, db, ctx, orderID)
	require.Len(t, got, 1)
	assert.Nil(t, got[0].LineItemID)
	assert.Equal(t, "Product B", got[0].ItemName, "the item's name stays")
}

func TestSalesOrderRefundRepo_Integration_RLSIsolatesTenants(t *testing.T) {
	t.Parallel()
	superDB, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	orderID, lineID := seedRefundOrder(t, superDB, ctxA)
	r, _ := createRefund(t, db, ctxA, omsDomain.SalesOrderRefund{SalesOrderID: orderID, LineItemID: &lineID, Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR"})

	assert.Empty(t, listRefunds(t, db, ctxB, orderID), "another tenant sees none of them")
	repo := repositories.NewSalesOrderRefundRepo(db)
	err := tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		_, err := repo.FindForUpdate(ctx, orderID, r.ID)
		return err
	})
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderRefundNotFound)
	err = tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		_, err := repo.FindByID(ctx, r.ID)
		return err
	})
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderRefundNotFound)
	var open map[string]int64
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		var err error
		open, err = repo.OpenMinorUnitsBySalesOrder(ctx, []string{orderID})
		return err
	}))
	assert.Empty(t, open)
	assert.Len(t, listRefunds(t, db, ctxA, orderID), 1)
}

// The migration gives orders flagged for a manual refund before it one
// open refund per refunded line, and leaves every other order alone.
func TestMigrationSalesOrderRefunds_Integration_backfillsFlaggedOrders(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	flagged, flaggedLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	notFlagged, notFlaggedLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)

	mig := newMigrator(t, dsn)
	mig.DownTo(20261224100100)
	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`UPDATE sales_orders SET needs_manual_refund_review = true, currency_code = 'EUR' WHERE id = ?`, flagged)
	exec(`UPDATE sales_order_line_items SET refunded_quantity = 2, refunded_amount_minor_units = 1090 WHERE id IN (?, ?)`, flaggedLine, notFlaggedLine)

	mig.UpTo(20261224120000)

	got := listRefunds(t, db, ctx, flagged)
	require.Len(t, got, 1)
	assert.Equal(t, flaggedLine, *got[0].LineItemID)
	assert.Equal(t, "Product B", got[0].ItemName)
	assert.Equal(t, int64(2), got[0].Quantity)
	assert.Equal(t, int64(1090), got[0].AmountMinorUnits)
	assert.Equal(t, "EUR", got[0].CurrencyCode)
	assert.Equal(t, omsDomain.RefundStateOpen, got[0].State)
	assert.Nil(t, got[0].SourceChangeID)
	assert.Empty(t, listRefunds(t, db, ctx, notFlagged), "an order not waiting for a manual refund gets none")
}

func TestSalesOrderRepo_Integration_ListFiltersByOpenRefund(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	owing, owingLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	paidBack, paidLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	paidOn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: owing, LineItemID: &owingLine, Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR"})
	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: paidBack, LineItemID: &paidLine, Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR",
		State: omsDomain.RefundStatePaid, PaidOn: &paidOn})

	var got []omsDomain.SalesOrder
	var total int64
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		got, total, err = repositories.NewSalesOrderRepo(db).List(ctx, omsDomain.ListSalesOrdersFilter{Limit: 10, RefundOpen: true})
		return err
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	assert.Equal(t, owing, got[0].ID, "only the order still owing a refund")
}

// #335: a refund keeps the value of its items apart from the money paid
// back, and one the added items paid entirely is settled.
func TestSalesOrderRefundRepo_Integration_GoodsAndSettled(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	paidOn := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{
		SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: 242, GoodsMinorUnits: 1041,
		CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchPending, SourceChangeID: refundChangeID(),
	})
	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{
		SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: 0, GoodsMinorUnits: 500,
		CurrencyCode: "EUR", State: omsDomain.RefundStatePaid, PaidOn: &paidOn, DispatchState: omsDomain.DispatchSettled, SourceChangeID: refundChangeID(),
	})
	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{
		SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: 500,
		CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchByHand, SourceChangeID: refundChangeID(),
	})

	got := listRefunds(t, db, ctx, orderID)
	require.Len(t, got, 3)
	byAmount := map[int64]omsDomain.SalesOrderRefund{}
	for _, r := range got {
		byAmount[r.AmountMinorUnits] = r
	}
	assert.Equal(t, int64(1041), byAmount[242].Goods())
	assert.Equal(t, omsDomain.DispatchSettled, byAmount[0].Dispatch())
	assert.Equal(t, int64(500), byAmount[0].Goods())
	assert.Equal(t, int64(500), byAmount[500].Goods(), "the same when nothing came off it")
	assert.Equal(t, int64(742), got.OpenMinorUnits(), "only money still owed")

	var stored *int64
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		return tx.Raw(`SELECT goods_minor_units FROM sales_order_refunds WHERE id = ?`, byAmount[500].ID).Scan(&stored).Error
	}))
	assert.Nil(t, stored, "NULL when the same: the previous release reads it back alike")

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		r := omsDomain.SalesOrderRefund{TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, LineItemID: &lineID, ItemName: "x", Quantity: 1,
			AmountMinorUnits: 900, GoodsMinorUnits: 800, CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchByHand}
		_, err := repositories.NewSalesOrderRefundRepo(db).Create(ctx, &r)
		return err
	})
	assert.Error(t, err, "never pays back more than the items are worth")
}

func refundChangeID() *string {
	id := uuid.NewString()
	return &id
}
