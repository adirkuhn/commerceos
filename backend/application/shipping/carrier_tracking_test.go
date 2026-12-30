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
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/tracking"
	"github.com/adirkuhn/commerceos/domain/webhooks"
)

// memCarrierEvents keeps each event once (tracking.Event.Key).
type memCarrierEvents map[string][]tracking.Event

func (m memCarrierEvents) AddNew(_ context.Context, id string, es []tracking.Event) error {
	for _, e := range es {
		known := false
		for _, k := range m[id] {
			known = known || k.Key() == e.Key()
		}
		if !known {
			m[id] = append(m[id], e)
		}
	}
	return nil
}

func (m memCarrierEvents) ListByShipmentID(_ context.Context, id string) ([]tracking.Event, error) {
	return m[id], nil
}

var at0 = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

func pickupPoint() *tracking.Address {
	return &tracking.Address{Name: "Corner shop", Street: "Main street", Number: "12", PostalCode: "1234 AB", City: "ENSCHEDE", Country: "NL"}
}

type webhookRig struct {
	shipment     *shippingDomain.Shipment
	shipmentRepo *fakeShipmentRepo
	outbox       *stubOutboxRepo
	events       memCarrierEvents
	stages       memStages
	status       integrationsDomain.TrackTraceResult
	run          func(tt integrationsDomain.TrackTraceResult)
}

func newWebhookRig(t *testing.T, carrier shippingDomain.Carrier) *webhookRig {
	t.Helper()
	r := &webhookRig{
		shipment: &shippingDomain.Shipment{ID: "s-1", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "555", Carrier: carrier},
		outbox:   &stubOutboxRepo{}, events: memCarrierEvents{}, stages: memStages{},
	}
	r.shipmentRepo = &fakeShipmentRepo{
		findByExternalShipmentIDFn: func(context.Context, string) (*shippingDomain.Shipment, error) { s := *r.shipment; return &s, nil },
		updateStatusFn:             func(context.Context, string, int, string, string, string) error { return nil },
	}
	statusEventRepo := &fakeShipmentStatusEventRepo{appendFn: func(context.Context, *shippingDomain.ShipmentStatusEvent) error { return nil }}
	conn := &integrationsDomain.Connection{ID: "conn-1", ConsumerSecretEncrypted: encryptedFor(t, "api-key")}
	connRepo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil }}
	client := &fakeCarrierClient{getTrackTraceFn: func(context.Context, string) (integrationsDomain.TrackTraceResult, error) { return r.status, nil }}
	r.run = func(tt integrationsDomain.TrackTraceResult) {
		r.status = tt
		uc := appshipping.NewHandleShipmentWebhookUseCase(newMockGormDB(t, 2), r.shipmentRepo, statusEventRepo, connRepo, &fakeSalesOrderRepo{},
			&fakeCarrierClientFactory{client: client}, testEncSecret, r.outbox).WithMessageStages(r.stages).WithCarrierEvents(r.events)
		envelope := webhooks.Envelope{TenantID: "tenant-1", Provider: "myparcel", RawPayload: myParcelHookPayload(555, tt.StatusCode, "")}
		require.NoError(t, uc.Execute(context.Background(), envelope))
		if saved := r.shipmentRepo.savedPickupPoints["s-1"]; len(saved) > 0 {
			r.shipment.PickupPoint = &saved[len(saved)-1]
		}
	}
	return r
}

func subjects(o *stubOutboxRepo) []string {
	var out []string
	for _, c := range o.calls {
		out = append(out, c.subject)
	}
	return out
}

// #407: each status read keeps the carrier's events, each once however
// often the same answer comes, and when they were read.
func TestStatusUpdate_keepsTheCarrierEventsOnce(t *testing.T) {
	r := newWebhookRig(t, shippingDomain.CarrierDPD)
	first := []tracking.Event{{Code: "AT_SENDING_DEPOT", Status: 3, At: at0}, {Code: "SHIPMENT", Status: 2, At: at0.Add(-time.Hour)}}
	r.run(integrationsDomain.TrackTraceResult{StatusCode: 3, StatusMain: "handed_to_carrier", CarrierEvents: first})
	r.run(integrationsDomain.TrackTraceResult{StatusCode: 5, StatusMain: "distribution", CarrierEventCode: "05",
		CarrierEvents: append([]tracking.Event{{Code: "05", Status: 5, At: at0.Add(time.Hour)}}, first...)})
	r.run(integrationsDomain.TrackTraceResult{StatusCode: 7, StatusMain: "delivered"}) // no history: nothing lost

	assert.Len(t, r.events["s-1"], 3)
	assert.Len(t, r.shipmentRepo.readAt["s-1"], 3)
}

// #407: at a pickup point with a full address the point is stored and
// recorded before the stage is told (the message reads it).
func TestStatusUpdate_storesThePickupPointBeforeTellingTheStage(t *testing.T) {
	r := newWebhookRig(t, shippingDomain.CarrierPostNL)
	r.run(integrationsDomain.TrackTraceResult{StatusCode: 8, StatusMain: "delivered", CarrierEventCode: "J02", Location: pickupPoint()})
	r.run(integrationsDomain.TrackTraceResult{StatusCode: 8, StatusMain: "delivered", CarrierEventCode: "J02", Location: pickupPoint()})

	require.Len(t, r.shipmentRepo.savedPickupPoints["s-1"], 1, "the same point again is not saved again")
	assert.Equal(t, *pickupPoint(), r.shipmentRepo.savedPickupPoints["s-1"][0])
	got := subjects(r.outbox)
	pointAt, stageAt := indexOf(got, events.ShipmentPickupPointChanged.Subject), indexOf(got, events.ShipmentStageReached.Subject)
	require.GreaterOrEqual(t, pointAt, 0)
	assert.Less(t, pointAt, stageAt)

	for _, c := range r.outbox.calls {
		if c.subject != events.ShipmentPickupPointChanged.Subject {
			continue
		}
		var e events.EntityAction
		require.NoError(t, json.Unmarshal(c.payload, &e))
		assert.Equal(t, "order-1", e.Data["sales_order_id"])
		assert.Contains(t, e.Changes, "pickup_point_address")
	}
}

// A sorting centre or a depot (a name only) or a location at another
// status is never stored as the pickup point, and never blocks the status.
func TestStatusUpdate_neverTakesADepotForThePickupPoint(t *testing.T) {
	r := newWebhookRig(t, shippingDomain.CarrierPostNL)
	r.run(integrationsDomain.TrackTraceResult{StatusCode: 4, StatusMain: "sorting", Location: pickupPoint()})
	r.run(integrationsDomain.TrackTraceResult{StatusCode: 8, StatusMain: "delivered", Location: &tracking.Address{Name: "SORTEERCENTRUM"}})

	assert.Empty(t, r.shipmentRepo.savedPickupPoints)
	assert.Equal(t, []string{"s-1:with_carrier", "s-1:pickup_ready"}, stageEvents(t, r.outbox))
}

// #406/#407: a poll that finds the same status still keeps the new events
// and tells a stage an event brings under it: DPD "03" at status 5.
func TestReconcile_sameStatusKeepsEventsAndTellsDPDOutForDelivery(t *testing.T) {
	stale := []shippingDomain.Shipment{{ID: "s-1", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "1",
		Carrier: shippingDomain.CarrierDPD, Status: 5, StatusMain: "distribution", Barcode: "B"}}
	shipmentRepo := &fakeShipmentRepo{
		findStaleNonTerminalFn: func(context.Context, time.Time, int) ([]shippingDomain.Shipment, error) { return stale, nil },
	}
	conn := &integrationsDomain.Connection{ID: "conn-1", ConsumerSecretEncrypted: encryptedFor(t, "api-key")}
	connRepo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil }}
	client := &fakeCarrierClient{getTrackTraceFn: func(context.Context, string) (integrationsDomain.TrackTraceResult, error) {
		return integrationsDomain.TrackTraceResult{StatusCode: 5, StatusMain: "distribution", CarrierEventCode: "03",
			CarrierEvents: []tracking.Event{{Code: "03", Status: 5, At: at0}}}, nil
	}}
	outboxRepo, stages, carrierEvents := &stubOutboxRepo{}, memStages{"s-1": {shippingDomain.StageWithCarrier}}, memCarrierEvents{}

	uc := appshipping.NewReconcileShipmentsUseCase(newMockGormDB(t, 2), shipmentRepo, &fakeShipmentStatusEventRepo{}, connRepo, &fakeSalesOrderRepo{},
		&fakeCarrierClientFactory{client: client}, testEncSecret, outboxRepo).WithMessageStages(stages).WithCarrierEvents(carrierEvents)
	result, err := uc.Execute(context.Background(), "conn-1")

	require.NoError(t, err)
	assert.Empty(t, result.Errors)
	assert.Equal(t, 0, result.Updated, "the status did not change")
	assert.Len(t, carrierEvents["s-1"], 1)
	assert.Equal(t, []string{"s-1:out_for_delivery"}, stageEvents(t, outboxRepo))
}
