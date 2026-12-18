//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestHandoverRepos_Integration: the ready list holds packed, open orders
// with an active label of the handler's carrier (a courier: own-delivery
// labels not assigned to another courier), newest packing first; a label
// goes out once; another tenant sees nothing. Run as the RLS-bound role.
func TestHandoverRepos_Integration(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, superDSN)
	tenantID, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	connectionID := seedMyParcelConnection(t, db, ctx)
	reader := repositories.NewHandoverPackageReader(app)
	repo := repositories.NewHandoverRepo(app)
	now := time.Now().UTC().Truncate(time.Second)

	couriers := repositories.NewCourierRepo(app)
	newCourier := func(name string) string {
		c, err := deliveriesDomain.NewCourier(tenantID, deliveriesDomain.CourierInput{Name: name, Kind: deliveriesDomain.CourierPerson, CurrencyCode: "EUR"})
		require.NoError(t, err)
		inTenant(t, app, ctx, func(ctx context.Context) error { return couriers.Create(ctx, c) })
		return c.ID
	}
	jan, piet := newCourier("Jan"), newCourier("Piet")

	type pkg struct{ order, shipment string }
	label := func(carrier shippingDomain.Carrier, barcode string, packedAgo time.Duration) pkg {
		t.Helper()
		orderID := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
		s := shippingDomain.Shipment{TenantID: tenantID, SalesOrderID: orderID, ConnectionID: connectionID, Carrier: carrier, ExternalShipmentID: barcode,
			Barcode: barcode, StatusMain: "registered", LabelFormat: shippingDomain.LabelFormatPDF, PackageType: shippingDomain.PackageTypePackage,
			RecipientPerson: "Jane " + barcode, RecipientPostalCode: "1012 LG", RecipientCity: "Amsterdam", RecipientCC: "NL"}
		inTenant(t, db, ctx, func(ctx context.Context) error {
			if err := repositories.NewShipmentRepo(db).Create(ctx, &s); err != nil {
				return err
			}
			if packedAgo == 0 {
				return nil
			}
			done := now.Add(-packedAgo)
			return repositories.NewPackingSessionRepo(db).Create(ctx, &omsDomain.PackingSession{TenantID: tenantID, SalesOrderID: orderID,
				Status: omsDomain.PackingSessionStatusCompleted, StartedAt: done, CompletedAt: &done})
		})
		return pkg{order: orderID, shipment: s.ID}
	}
	older := label(shippingDomain.CarrierPostNL, "3SOLD", 2*time.Hour)
	newer := label(shippingDomain.CarrierPostNL, "3SNEW", time.Hour)
	label(shippingDomain.CarrierPostNL, "3SUNPACKED", 0)
	label(shippingDomain.CarrierDPD, "DPD1", time.Hour)
	shipped := label(shippingDomain.CarrierPostNL, "3SSHIPPED", time.Hour)
	require.NoError(t, db.Exec("UPDATE sales_orders SET status = 'shipped' WHERE id = ?", shipped.order).Error)
	cancelled := label(shippingDomain.CarrierPostNL, "3SCANCELLED", time.Hour)
	require.NoError(t, db.Exec("UPDATE shipments SET cancelled_at = NOW() WHERE id = ?", cancelled.shipment).Error)
	ownFree := label(shippingDomain.CarrierOwnDelivery, "OWN1", time.Hour)
	ownJan := label(shippingDomain.CarrierOwnDelivery, "OWN2", 2*time.Hour)
	ownPiet := label(shippingDomain.CarrierOwnDelivery, "OWN3", time.Hour)
	assignments := repositories.NewDeliveryAssignmentRepo(app)
	for orderID, courierID := range map[string]string{ownJan.order: jan, ownPiet.order: piet} {
		a := deliveriesDomain.Assignment{TenantID: tenantID, SalesOrderID: orderID, CourierID: courierID, DeliveryDate: now, AssignedAt: now, UpdatedAt: now}
		inTenant(t, app, ctx, func(ctx context.Context) error { return assignments.Upsert(ctx, &a) })
	}

	ready := func(ctx context.Context, handler, search string) []string {
		t.Helper()
		h, err := shippingDomain.ParseHandoverHandler(handler)
		require.NoError(t, err)
		var ids []string
		require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error {
			pkgs, total, err := reader.ListReady(ctx, shippingDomain.HandoverReadyFilter{Handler: h, Search: search}, 10, 0)
			assert.Equal(t, int64(len(pkgs)), total)
			for _, p := range pkgs {
				ids = append(ids, p.ShipmentID)
			}
			return err
		}))
		return ids
	}

	assert.Equal(t, []string{newer.shipment, older.shipment}, ready(ctx, "carrier:postnl", ""))
	assert.Equal(t, []string{older.shipment}, ready(ctx, "carrier:postnl", "3sold"))
	assert.Equal(t, []string{ownFree.shipment, ownJan.shipment}, ready(ctx, "courier:"+jan, ""))
	assert.Empty(t, ready(otherCtx, "carrier:postnl", ""))

	var found []shippingDomain.HandoverPackage
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		found, err = reader.FindByCode(ctx, "3snew")
		return err
	})
	require.Len(t, found, 1)
	assert.Equal(t, newer.order, found[0].SalesOrderID)
	assert.True(t, found[0].Packed)
	assert.Equal(t, "Jane 3SNEW", found[0].RecipientName)
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		found, err = reader.FindByShipmentIDs(ctx, []string{ownPiet.shipment, cancelled.shipment})
		return err
	})
	require.Len(t, found, 1, "a cancelled label is not a package")
	assert.Equal(t, piet, found[0].CourierID)

	h, _ := shippingDomain.ParseHandoverHandler("carrier:postnl")
	handover := &shippingDomain.Handover{Handler: h, CreatedBy: "user-1", Items: []shippingDomain.HandoverItem{
		{ShipmentID: newer.shipment, SalesOrderID: newer.order, OrderNumber: "1", Barcode: "3SNEW", RecipientName: "Jane", PostalCode: "1012 LG", City: "Amsterdam"},
		{ShipmentID: older.shipment, SalesOrderID: older.order, Barcode: "3SOLD"},
	}}
	inTenant(t, app, ctx, func(ctx context.Context) error { return repo.Create(ctx, handover) })
	require.NotEmpty(t, handover.ID)
	assert.Empty(t, ready(ctx, "carrier:postnl", ""))

	again := &shippingDomain.Handover{Handler: h, Items: []shippingDomain.HandoverItem{{ShipmentID: older.shipment, SalesOrderID: older.order}}}
	err := tenant.WithTenant(ctx, app, func(ctx context.Context) error { return repo.Create(ctx, again) })
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverAlreadyHandedOver)

	var got *shippingDomain.Handover
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		got, err = repo.Get(ctx, handover.ID)
		return err
	})
	assert.Equal(t, shippingDomain.CarrierKeyPostNL, got.Handler.Carrier)
	assert.Equal(t, []string{newer.order, older.order}, got.SalesOrderIDs())
	assert.Equal(t, "1012 LG", got.Items[0].PostalCode)

	var list []shippingDomain.Handover
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		list, err = repo.ListSince(ctx, now.Add(-time.Hour), &h)
		return err
	})
	require.Len(t, list, 1)
	courierHandler, _ := shippingDomain.ParseHandoverHandler("courier:" + jan)
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		list, err = repo.ListSince(ctx, now.Add(-time.Hour), &courierHandler)
		return err
	})
	assert.Empty(t, list)
	inTenant(t, app, otherCtx, func(ctx context.Context) error {
		_, err := repo.Get(ctx, handover.ID)
		assert.ErrorIs(t, err, shippingDomain.ErrHandoverNotFound)
		return nil
	})
}
