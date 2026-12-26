//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

func listToPay(t *testing.T, db *gorm.DB, ctx context.Context, f omsDomain.RefundsToPayFilter) omsDomain.RefundsToPayPage {
	t.Helper()
	f, err := f.Normalize()
	require.NoError(t, err)
	var out omsDomain.RefundsToPayPage
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		out, err = repositories.NewRefundsToPayRepo(db).ListToPay(ctx, f)
		return err
	}))
	return out
}

// seedWooOrigin makes orderID a WooCommerce shop order (#1234 there) of a
// sales channel named after the shop.
func seedWooOrigin(t *testing.T, db *gorm.DB, ctx context.Context, orderID, storeURL string) (channelID string) {
	t.Helper()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		conn := &integrationsDomain.Connection{TenantID: tenant.IDFromContext(ctx), Provider: integrationsDomain.ProviderWooCommerce,
			StoreURL: integrationsDomain.StoreURL(storeURL), ConsumerKey: "ck", ConsumerSecretEncrypted: "x",
			Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewConnectionRepo(db).Create(ctx, conn); err != nil {
			return err
		}
		tx, _ := txctx.FromContext(ctx)
		if err := tx.Raw(`INSERT INTO sales_channels (tenant_id, name, type, connection_id, enrollment_mode)
			VALUES (?, 'Example shop', 'woocommerce', ?, 'all') RETURNING id`, tenant.IDFromContext(ctx), conn.ID).Scan(&channelID).Error; err != nil {
			return err
		}
		if err := repositories.NewSalesOrderRepo(db).Update(ctx, orderID, map[string]any{
			"sales_channel_id": channelID, "billing_first_name": "Ada", "billing_last_name": "Example",
			"payment_method_title": "iDEAL", "currency_code": "EUR",
		}); err != nil {
			return err
		}
		connID := conn.ID
		return appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)).Record(ctx, integrationsDomain.SalesOrderOriginInput{
			TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, Origin: integrationsDomain.OriginWooCommerce,
			ConnectionID: &connID, ExternalOrderID: "1234", CreatedAt: now,
		})
	}))
	return channelID
}

func TestRefundsToPayRepo_Integration_ListsOpenRefundsWithTheirOrder(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	wooOrder, wooLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	channelID := seedWooOrigin(t, db, ctx, wooOrder, "https://shop.example")
	manualOrder, manualLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)

	base := time.Now().Add(-time.Hour)
	refund := func(orderID, lineID string, amount int64, route string, state omsDomain.DispatchState, at time.Duration) omsDomain.SalesOrderRefund {
		r, _ := createRefund(t, db, ctx, omsDomain.SalesOrderRefund{
			SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: amount,
			CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, Reason: "out of stock", Route: route, DispatchState: state,
			CreatedAt: base.Add(at),
		})
		return r
	}
	failed := refund(wooOrder, wooLine, 545, omsDomain.RefundRouteWooCommerce, omsDomain.DispatchFailed, time.Minute)
	byHand := refund(manualOrder, manualLine, 1000, "", omsDomain.DispatchByHand, 2*time.Minute)
	wooByHand := refund(wooOrder, wooLine, 200, omsDomain.RefundRouteWooCommerce, omsDomain.DispatchByHand, 3*time.Minute)
	paid := refund(manualOrder, manualLine, 300, "", omsDomain.DispatchByHand, 4*time.Minute)
	dismissed := refund(manualOrder, manualLine, 400, "", omsDomain.DispatchByHand, 5*time.Minute)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		refunds := repositories.NewSalesOrderRefundRepo(db)
		paid.MarkPaid(omsDomain.RefundPayment{PaidOn: time.Now()})
		if err := refunds.SavePayment(ctx, paid); err != nil {
			return err
		}
		dismissed.State, dismissed.DispatchState, dismissed.DispatchNote = omsDomain.RefundStateDismissed, omsDomain.DispatchNotNeeded, "replacement sent"
		return repositories.NewSalesOrderRefundRepo(db).SaveDispatch(ctx, dismissed)
	}))

	all := listToPay(t, db, ctx, omsDomain.RefundsToPayFilter{})
	require.Len(t, all.Refunds, 3, "paid and dismissed refunds are not listed")
	assert.Equal(t, int64(3), all.Total)
	assert.Equal(t, []string{wooByHand.ID, byHand.ID, failed.ID}, []string{all.Refunds[0].Refund.ID, all.Refunds[1].Refund.ID, all.Refunds[2].Refund.ID}, "newest first")
	assert.Equal(t, map[omsDomain.DispatchState]int64{omsDomain.DispatchByHand: 2, omsDomain.DispatchFailed: 1,
		omsDomain.DispatchPending: 0, omsDomain.DispatchCheckByHand: 0}, all.ByState)

	woo := all.Refunds[2]
	assert.Equal(t, "Ada Example", woo.CustomerName)
	assert.Equal(t, "iDEAL", woo.PaymentMethod)
	assert.Equal(t, "Example shop", woo.SalesChannel)
	require.NotNil(t, woo.SalesChannelID)
	assert.Equal(t, channelID, *woo.SalesChannelID)
	assert.Equal(t, "woocommerce", woo.Origin)
	assert.Equal(t, "1234", woo.ExternalOrderID)
	assert.Equal(t, "https://shop.example/wp-admin/admin.php?page=wc-orders&action=edit&id=1234", woo.ShopOrderURL)
	assert.Equal(t, int64(545), woo.Refund.AmountMinorUnits)
	assert.Empty(t, all.Refunds[1].ShopOrderURL, "an order made here has no shop page")

	failedOnly := listToPay(t, db, ctx, omsDomain.RefundsToPayFilter{States: []omsDomain.DispatchState{omsDomain.DispatchFailed}})
	require.Len(t, failedOnly.Refunds, 1)
	assert.Equal(t, failed.ID, failedOnly.Refunds[0].Refund.ID)
	assert.Equal(t, int64(1), failedOnly.Total)
	assert.Equal(t, int64(2), failedOnly.ByState[omsDomain.DispatchByHand], "the counts per state ignore the state filter")

	route := omsDomain.RefundRouteWooCommerce
	byRoute := listToPay(t, db, ctx, omsDomain.RefundsToPayFilter{Route: &route})
	assert.Equal(t, int64(2), byRoute.Total)
	none := omsDomain.RouteNone
	noRoute := listToPay(t, db, ctx, omsDomain.RefundsToPayFilter{Route: &none})
	require.Len(t, noRoute.Refunds, 1)
	assert.Equal(t, byHand.ID, noRoute.Refunds[0].Refund.ID)
	byChannel := listToPay(t, db, ctx, omsDomain.RefundsToPayFilter{SalesChannelID: &channelID})
	assert.Equal(t, int64(2), byChannel.Total)

	page2 := listToPay(t, db, ctx, omsDomain.RefundsToPayFilter{Page: 2, PerPage: 2})
	require.Len(t, page2.Refunds, 1)
	assert.Equal(t, failed.ID, page2.Refunds[0].Refund.ID)
	assert.Equal(t, int64(3), page2.Total)

	// RLS: another shop sees none of them, through the app's own role.
	app := newAppRoleDB(t, dsn)
	_, other := newTestTenant()
	assert.Empty(t, listToPay(t, app, other, omsDomain.RefundsToPayFilter{}).Refunds)
	assert.Equal(t, int64(3), listToPay(t, app, ctx, omsDomain.RefundsToPayFilter{}).Total)
}

func TestAutoRefundSettingsRepo_Integration_SetGetAndIsolation(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	_, ctx := newTestTenant()
	_, other := newTestTenant()
	repo := repositories.NewAutoRefundSettingsRepo(app)
	get := func(ctx context.Context) omsDomain.AutoRefundSettings {
		var out omsDomain.AutoRefundSettings
		require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error {
			var err error
			out, err = repo.Get(ctx)
			return err
		}))
		return out
	}
	assert.Empty(t, get(ctx), "nothing saved: every route takes its default")

	set := func(route string, on bool) {
		require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error { return repo.Set(ctx, route, on) }))
	}
	set(omsDomain.RefundRouteWooCommerce, true)
	set(omsDomain.RefundRouteStripe, false)
	set(omsDomain.RefundRouteWooCommerce, false)
	set(omsDomain.RefundRouteWooCommerce, true)
	assert.Equal(t, omsDomain.AutoRefundSettings{omsDomain.RefundRouteWooCommerce: true, omsDomain.RefundRouteStripe: false}, get(ctx))
	assert.Empty(t, get(other), "another shop's switches are its own")

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewAutoRefundSettingsRepo(db).Set(ctx, "bol", true)
	})
	assert.Error(t, err, "the database knows the switchable routes too")
}
