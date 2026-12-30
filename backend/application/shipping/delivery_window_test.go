package shipping_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/webhooks"
)

func testWindow(t *testing.T, fromHour, untilHour int) *deliverywindow.Window {
	t.Helper()
	w, ok := deliverywindow.New(time.Date(2026, 7, 15, fromHour, 0, 0, 0, time.UTC), time.Date(2026, 7, 15, untilHour, 0, 0, 0, time.UTC),
		"expected", "Europe/Amsterdam")
	require.True(t, ok)
	return &w
}

// windowEvents is every ShipmentDeliveryWindowChanged the outbox got.
func windowEvents(t *testing.T, o *stubOutboxRepo) []events.EntityAction {
	var out []events.EntityAction
	for _, c := range o.calls {
		if c.subject != events.ShipmentDeliveryWindowChanged.Subject {
			continue
		}
		var e events.EntityAction
		require.NoError(t, json.Unmarshal(c.payload, &e))
		out = append(out, e)
	}
	return out
}

// #387: the window rides the status's own tracktrace call and is saved in
// the same transaction, before the stage is told; a changed window is
// saved again but sends no second message; a status without one keeps the
// last.
func TestHandleShipmentWebhook_savesTheDeliveryWindowAndTellsTheStageOnce(t *testing.T) {
	shipment := &shippingDomain.Shipment{ID: "s-1", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "555", Carrier: shippingDomain.CarrierPostNL, Status: 3, StatusMain: "handed_to_carrier"}
	shipmentRepo := &fakeShipmentRepo{
		findByExternalShipmentIDFn: func(context.Context, string) (*shippingDomain.Shipment, error) { s := *shipment; return &s, nil },
		updateStatusFn:             func(context.Context, string, int, string, string, string) error { return nil },
	}
	statusEventRepo := &fakeShipmentStatusEventRepo{appendFn: func(context.Context, *shippingDomain.ShipmentStatusEvent) error { return nil }}
	conn := &integrationsDomain.Connection{ID: "conn-1", ConsumerSecretEncrypted: encryptedFor(t, "api-key")}
	connRepo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil }}
	var status integrationsDomain.TrackTraceResult
	client := &fakeCarrierClient{getTrackTraceFn: func(context.Context, string) (integrationsDomain.TrackTraceResult, error) { return status, nil }}
	outboxRepo := &stubOutboxRepo{}
	stages := memStages{"s-1": {shippingDomain.StageWithCarrier}}

	first, later := testWindow(t, 15, 17), testWindow(t, 16, 18)
	for _, w := range []*deliverywindow.Window{first, first, later, nil} {
		status = integrationsDomain.TrackTraceResult{StatusCode: 5, StatusMain: "distribution", DeliveryWindow: w}
		uc := appshipping.NewHandleShipmentWebhookUseCase(newMockGormDB(t, 2), shipmentRepo, statusEventRepo, connRepo, &fakeSalesOrderRepo{},
			&fakeCarrierClientFactory{client: client}, testEncSecret, outboxRepo).WithMessageStages(stages)
		envelope := webhooks.Envelope{TenantID: "tenant-1", Provider: "myparcel", RawPayload: myParcelHookPayload(555, 5, "")}
		require.NoError(t, uc.Execute(context.Background(), envelope))
		if saved := shipmentRepo.savedWindows["s-1"]; len(saved) > 0 {
			shipment.DeliveryWindow = &saved[len(saved)-1]
		}
	}

	require.Len(t, shipmentRepo.savedWindows["s-1"], 2, "the first window and the changed one; the same again and none are not saved")
	assert.True(t, later.Same(shipment.DeliveryWindow), "no window keeps the last")
	assert.Equal(t, []string{"s-1:out_for_delivery"}, stageEvents(t, outboxRepo), "a changed window sends no second message")

	recorded := windowEvents(t, outboxRepo)
	require.Len(t, recorded, 2)
	assert.Equal(t, "s-1", recorded[1].EntityID)
	assert.Equal(t, "order-1", recorded[1].Data["sales_order_id"])
	assert.Contains(t, recorded[1].Changes, "delivery_window_start")

	// The window is saved before the stage is told: the message reads it.
	var subjects []string
	for _, c := range outboxRepo.calls {
		subjects = append(subjects, c.subject)
	}
	windowAt, stageAt := indexOf(subjects, events.ShipmentDeliveryWindowChanged.Subject), indexOf(subjects, events.ShipmentStageReached.Subject)
	assert.Less(t, windowAt, stageAt)
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

// A poll that finds the same status but a new window still saves it.
func TestReconcileShipments_statusUnchangedButNewWindow_savesTheWindow(t *testing.T) {
	stale := []shippingDomain.Shipment{
		{ID: "s-1", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "1", Status: 5, StatusMain: "distribution", Barcode: "3S"},
	}
	shipmentRepo := &fakeShipmentRepo{
		findStaleNonTerminalFn: func(context.Context, time.Time, int) ([]shippingDomain.Shipment, error) { return stale, nil },
	}
	statusEventRepo := &fakeShipmentStatusEventRepo{appendFn: func(context.Context, *shippingDomain.ShipmentStatusEvent) error {
		t.Fatal("no status event for an unchanged status")
		return nil
	}}
	conn := &integrationsDomain.Connection{ID: "conn-1", ConsumerSecretEncrypted: encryptedFor(t, "api-key")}
	connRepo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil }}
	w := testWindow(t, 15, 17)
	client := &fakeCarrierClient{getTrackTraceFn: func(context.Context, string) (integrationsDomain.TrackTraceResult, error) {
		return integrationsDomain.TrackTraceResult{StatusCode: 5, StatusMain: "distribution", DeliveryWindow: w}, nil
	}}
	outboxRepo := &stubOutboxRepo{}

	uc := appshipping.NewReconcileShipmentsUseCase(newMockGormDB(t, 2), shipmentRepo, statusEventRepo, connRepo, &fakeSalesOrderRepo{},
		&fakeCarrierClientFactory{client: client}, testEncSecret, outboxRepo)
	result, err := uc.Execute(context.Background(), "conn-1")

	require.NoError(t, err)
	assert.Empty(t, result.Errors)
	require.Len(t, shipmentRepo.savedWindows["s-1"], 1)
	assert.Len(t, windowEvents(t, outboxRepo), 1)
	assert.Empty(t, stageEvents(t, outboxRepo))
}
