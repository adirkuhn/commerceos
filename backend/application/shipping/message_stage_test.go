package shipping_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/webhooks"
)

type memStages map[string][]shippingDomain.MessageStage

func (m memStages) Told(_ context.Context, id string) ([]shippingDomain.MessageStage, error) {
	return m[id], nil
}
func (m memStages) Add(_ context.Context, id string, s shippingDomain.MessageStage) (bool, error) {
	for _, t := range m[id] {
		if t == s {
			return false, nil
		}
	}
	m[id] = append(m[id], s)
	return true, nil
}

// stageEvents is every ShipmentStageReached the outbox got: shipment:stage.
func stageEvents(t *testing.T, o *stubOutboxRepo) []string {
	var out []string
	for _, c := range o.calls {
		if c.subject != events.ShipmentStageReached.Subject {
			continue
		}
		var e events.EntityAction
		require.NoError(t, json.Unmarshal(c.payload, &e))
		assert.Equal(t, "order-1", e.Data["sales_order_id"])
		assert.Equal(t, e.EntityID+":"+e.Data["stage"].(string), e.Data["message_key"])
		out = append(out, e.EntityID+":"+e.Data["stage"].(string))
	}
	return out
}

// #343: each webhook reports the parcel's status; the customer hears of
// each stage once, and never of a stage after a later one.
func TestHandleShipmentWebhook_tellsEachStageOnce(t *testing.T) {
	shipments := map[string]*shippingDomain.Shipment{
		"555": {ID: "s-1", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "555"},
		"556": {ID: "s-2", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "556"},
	}
	shipmentRepo := &fakeShipmentRepo{
		findByExternalShipmentIDFn: func(_ context.Context, id string) (*shippingDomain.Shipment, error) { return shipments[id], nil },
		updateStatusFn:             func(context.Context, string, int, string, string, string) error { return nil },
	}
	statusEventRepo := &fakeShipmentStatusEventRepo{appendFn: func(context.Context, *shippingDomain.ShipmentStatusEvent) error { return nil }}
	conn := &integrationsDomain.Connection{ID: "conn-1", ConsumerSecretEncrypted: encryptedFor(t, "api-key")}
	connRepo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil }}
	var status integrationsDomain.TrackTraceResult
	client := &fakeCarrierClient{getTrackTraceFn: func(context.Context, string) (integrationsDomain.TrackTraceResult, error) { return status, nil }}
	outboxRepo := &stubOutboxRepo{}
	stages := memStages{}

	steps := []struct {
		shipment int
		code     int
		main     string
	}{
		{555, 2, "registered"}, {555, 3, "handed_to_carrier"}, {555, 3, "handed_to_carrier"}, // repeated webhook
		{555, 7, "delivered"}, {555, 5, "distribution"}, // late
		{556, 8, "delivered"}, // second shipment, at a pickup point
		{556, 9, "delivered"}, // picked up
	}
	for _, s := range steps {
		status = integrationsDomain.TrackTraceResult{StatusCode: s.code, StatusMain: s.main}
		uc := appshipping.NewHandleShipmentWebhookUseCase(newMockGormDB(t, 2), shipmentRepo, statusEventRepo, connRepo, &fakeSalesOrderRepo{},
			&fakeCarrierClientFactory{client: client}, testEncSecret, outboxRepo).WithMessageStages(stages)
		envelope := webhooks.Envelope{TenantID: "tenant-1", Provider: "myparcel", RawPayload: myParcelHookPayload(int64(s.shipment), s.code, "")}
		require.NoError(t, uc.Execute(context.Background(), envelope))
	}

	assert.Equal(t, []string{"s-1:label_created", "s-1:with_carrier", "s-1:delivered", "s-2:pickup_ready", "s-2:delivered"}, stageEvents(t, outboxRepo))
}

// Without stages wired, nothing is told (the refresh and backfill paths).
func TestHandleShipmentWebhook_noStagesTellsNothing(t *testing.T) {
	shipment := &shippingDomain.Shipment{ID: "s-1", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "555"}
	shipmentRepo := &fakeShipmentRepo{
		findByExternalShipmentIDFn: func(context.Context, string) (*shippingDomain.Shipment, error) { return shipment, nil },
		updateStatusFn:             func(context.Context, string, int, string, string, string) error { return nil },
	}
	conn := &integrationsDomain.Connection{ID: "conn-1", ConsumerSecretEncrypted: encryptedFor(t, "api-key")}
	client := &fakeCarrierClient{getTrackTraceFn: func(context.Context, string) (integrationsDomain.TrackTraceResult, error) {
		return integrationsDomain.TrackTraceResult{StatusCode: 7, StatusMain: "delivered"}, nil
	}}
	outboxRepo := &stubOutboxRepo{}
	uc := appshipping.NewHandleShipmentWebhookUseCase(newMockGormDB(t, 2), shipmentRepo,
		&fakeShipmentStatusEventRepo{appendFn: func(context.Context, *shippingDomain.ShipmentStatusEvent) error { return nil }},
		&mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil }},
		&fakeSalesOrderRepo{}, &fakeCarrierClientFactory{client: client}, testEncSecret, outboxRepo)
	require.NoError(t, uc.Execute(context.Background(), webhooks.Envelope{TenantID: "tenant-1", Provider: "myparcel", RawPayload: myParcelHookPayload(555, 7, "")}))
	assert.Empty(t, stageEvents(t, outboxRepo))
}
