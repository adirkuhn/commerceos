//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #387: the expected delivery time is stored on the shipment and read back
// in its own time zone.
func TestShipmentRepo_Integration_SaveDeliveryWindow(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orderID := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	connectionID := seedMyParcelConnection(t, db, ctx)
	repo := repositories.NewShipmentRepo(db)

	var id string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := shippingDomain.Shipment{
			TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, ConnectionID: connectionID,
			Carrier: shippingDomain.CarrierPostNL, ExternalShipmentID: "387", Status: 5, StatusMain: "distribution",
			LabelFormat: shippingDomain.LabelFormatPDF, RecipientPerson: "P", RecipientStreet: "S", RecipientCity: "C", RecipientCC: "NL",
		}
		err := repo.Create(ctx, &s)
		id = s.ID
		return err
	}))

	find := func() *shippingDomain.Shipment {
		var s *shippingDomain.Shipment
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			s, err = repo.FindByID(ctx, id)
			return err
		}))
		return s
	}
	assert.Nil(t, find().DeliveryWindow, "none known yet")

	w, ok := deliverywindow.New(time.Date(2026, 7, 15, 15, 15, 0, 0, time.UTC), time.Date(2026, 7, 15, 17, 45, 0, 0, time.UTC),
		"expected", "Europe/Amsterdam")
	require.True(t, ok)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.SaveDeliveryWindow(ctx, id, w) }))

	got := find().DeliveryWindow
	require.NotNil(t, got)
	assert.True(t, w.Same(got), "%+v", got)
	assert.Equal(t, "17:15", got.Start.Format("15:04"), "in the window's own zone")
	assert.Equal(t, "Europe/Amsterdam", got.Start.Location().String())

	// A status update keeps the window.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repo.UpdateStatus(ctx, id, 7, "delivered", "", "")
	}))
	assert.NotNil(t, find().DeliveryWindow)
}
