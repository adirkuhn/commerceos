//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/tracking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func seedShipment407(t *testing.T) (context.Context, func(func(context.Context) error), string) {
	t.Helper()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orderID := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	connectionID := seedMyParcelConnection(t, db, ctx)
	in := func(fn func(context.Context) error) { require.NoError(t, tenant.WithTenant(ctx, db, fn)) }
	var id string
	in(func(ctx context.Context) error {
		s := shippingDomain.Shipment{
			TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, ConnectionID: connectionID,
			Carrier: shippingDomain.CarrierDPD, ExternalShipmentID: "407", Status: 5, StatusMain: "distribution",
			LabelFormat: shippingDomain.LabelFormatPDF, RecipientPerson: "P", RecipientStreet: "S", RecipientCity: "C", RecipientCC: "NL",
		}
		err := repositories.NewShipmentRepo(db).Create(ctx, &s)
		id = s.ID
		return err
	})
	return ctx, in, id
}

// #407: each event once, however often it is read; two events at one
// time are two; newest first.
func TestCarrierEventRepo_Integration_AddNewSkipsWhatIsStored(t *testing.T) {
	t.Parallel()
	_, in, id := seedShipment407(t)
	repo := repositories.NewCarrierEventRepo()
	at := time.Date(2026, 12, 30, 16, 1, 25, 0, time.UTC)
	first := []tracking.Event{
		{Code: "05", Status: 5, Description: "Onderweg", At: at},
		{Code: "PickedUp", Status: 3, Description: "Pakket ontvangen", At: at.Add(-time.Hour)},
	}
	in(func(ctx context.Context) error { return repo.AddNew(ctx, id, first) })
	in(func(ctx context.Context) error {
		return repo.AddNew(ctx, id, append([]tracking.Event{{Code: "BetweenDepots", Status: 5, Description: "In behandeling bij DPD", At: at}}, first...))
	})
	in(func(ctx context.Context) error { return repo.AddNew(ctx, id, nil) })
	in(func(ctx context.Context) error {
		return repo.AddNew(ctx, id, []tracking.Event{{Code: "03", Status: 5, At: at.Add(14 * time.Hour)}, {Code: "03", Status: 5, At: at.Add(14 * time.Hour)}})
	})

	var got []tracking.Event
	in(func(ctx context.Context) error {
		var err error
		got, err = repo.ListByShipmentID(ctx, id)
		return err
	})
	codes := make([]string, len(got))
	for i, e := range got {
		codes[i] = e.Code
	}
	assert.Equal(t, []string{"03", "BetweenDepots", "05", "PickedUp"}, codes)
	assert.True(t, got[2].At.Equal(at))
	assert.Equal(t, "Onderweg", got[2].Description)
}

// #407: the pickup point and the read time are kept on the shipment; the
// read time does not touch updated_at (the poll's clock).
func TestShipmentRepo_Integration_PickupPointAndCarrierEventsRead(t *testing.T) {
	t.Parallel()
	_, in, id := seedShipment407(t)
	repo := repositories.NewShipmentRepo(nil) // the transaction comes with ctx
	find := func() *shippingDomain.Shipment {
		var s *shippingDomain.Shipment
		in(func(ctx context.Context) error {
			var err error
			s, err = repo.FindByID(ctx, id)
			return err
		})
		return s
	}
	before := find()
	assert.Nil(t, before.PickupPoint)
	assert.Nil(t, before.CarrierEventsReadAt)

	p := tracking.Address{Name: "Corner shop", Street: "Main street", Number: "12", NumberSuffix: "a", PostalCode: "1234 AB", City: "ENSCHEDE", Country: "NL"}
	in(func(ctx context.Context) error { return repo.SavePickupPoint(ctx, id, p) })
	readAt := time.Date(2026, 12, 30, 20, 0, 0, 0, time.UTC)
	afterSave := find()
	in(func(ctx context.Context) error { return repo.MarkCarrierEventsRead(ctx, id, readAt) })

	got := find()
	require.NotNil(t, got.PickupPoint)
	assert.Equal(t, p, *got.PickupPoint)
	require.NotNil(t, got.CarrierEventsReadAt)
	assert.True(t, got.CarrierEventsReadAt.Equal(readAt))
	assert.True(t, got.UpdatedAt.Equal(afterSave.UpdatedAt), "reading the carrier is not a change")
}
