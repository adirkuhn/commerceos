//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/carriers"
	"github.com/adirkuhn/commerceos/infrastructure/pdf/docpdf"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type noOwnMethods struct{}

func (noOwnMethods) OwnDeliveryMethods(context.Context) (omsDomain.OwnDeliveryMethods, error) {
	return nil, nil
}

// TestOwnDeliveryLabel_Integration_makePrintCancel runs the own-delivery
// label end to end on the real schema: made and stored on the built-in
// connection, printed through the usual label use case, cancelled through
// the usual cancel one, then made again with the next barcode.
func TestOwnDeliveryLabel_Integration_makePrintCancel(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	const secret = "integration-secret"
	now := time.Now()

	var orderID string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tid := tenant.IDFromContext(ctx)
		w := &invDomain.Warehouse{TenantID: tid, Name: "W", Active: true, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewWarehouseRepo(db).Create(ctx, w); err != nil {
			return err
		}
		o := omsDomain.SalesOrder{TenantID: tid, WarehouseID: w.ID, CurrencyCode: "EUR", Number: "29371", ShippingMethod: "cb_frozen_delivery",
			Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: now, CreatedAt: now,
			Shipping: omsDomain.Address{FirstName: "Jane", LastName: "Doe", Address1: "Damrak 1", Postcode: "1012 AB", City: "Amsterdam", Country: "NL", Phone: "+316"}}
		date, _ := time.Parse(time.DateOnly, "2026-12-12")
		o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: date, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}})
		if err := repositories.NewSalesOrderRepo(db).Create(ctx, &o); err != nil {
			return err
		}
		orderID = o.ID
		return nil
	}))

	shipments := repositories.NewShipmentRepo(db)
	labels := repositories.NewShipmentLabelRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	conns := carriers.WithOwnDeliveryConnection(repositories.NewConnectionRepo(db), secret)
	addresses := appshipping.NewShipmentAddressResolver(repositories.NewShippingPreferencesRepo(db), repositories.NewCompanyProfileRepo(db))
	create := appshipping.NewCreateOwnDeliveryLabelUseCase(db, repositories.NewSalesOrderRepo(db), noOwnMethods{}, repositories.NewShippingPreferencesRepo(db), shipments, labels,
		addresses, repositories.NewTenantSettingsRepo(db), docpdf.DeliveryLabelRenderer{}, outbox, nil)

	in := appshipping.CreateOwnDeliveryLabelInput{SalesOrderID: orderID, UserID: "user-1"}
	made, err := create.Execute(ctx, in)
	require.NoError(t, err)
	assert.Equal(t, "OWN29371", made.Barcode)
	assert.Equal(t, shippingDomain.CarrierOwnDelivery, made.Carrier)

	again, err := create.Execute(ctx, in)
	require.NoError(t, err)
	assert.Equal(t, made.ID, again.ID, "the active label comes back")

	label, err := appshipping.NewGetShipmentLabelUseCase(db, shipments, conns, repositories.NewShippingConnectionSettingsRepo(db), carriers.NewDefaultRegistry(), secret, labels).
		Execute(ctx, made.ID, "")
	require.NoError(t, err)
	assert.Equal(t, "application/pdf", label.ContentType)
	assert.Equal(t, "%PDF", string(label.Data[:4]))

	cancelled, err := appshipping.NewCancelShipmentUseCase(db, conns, shipments, carriers.NewDefaultRegistry(), secret, nil, outbox).
		Execute(ctx, appshipping.CancelShipmentInput{ShipmentID: made.ID})
	require.NoError(t, err)
	assert.True(t, cancelled.DeletedOnMyParcel, "nothing outside to delete")

	remade, err := create.Execute(ctx, in)
	require.NoError(t, err)
	assert.NotEqual(t, made.ID, remade.ID)
	assert.Equal(t, "OWN29371-2", remade.Barcode)
}
