package consumers_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubPushRefusedHandler struct {
	refusals []appchannels.BolPushRefused
	eventIDs []string
	tenants  []string
}

func (s *stubPushRefusedHandler) Execute(ctx context.Context, eventID string, r appchannels.BolPushRefused) error {
	s.refusals = append(s.refusals, r)
	s.eventIDs = append(s.eventIDs, eventID)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return nil
}

// rememberingProcessed marks events processed for later deliveries, as the
// real processed_events table does.
type rememberingProcessed struct{ done map[string]bool }

func (r *rememberingProcessed) IsProcessed(_ context.Context, eventID, consumer string) (bool, error) {
	return r.done[key(eventID, consumer)], nil
}
func (r *rememberingProcessed) MarkProcessed(_ context.Context, eventID, consumer string) error {
	r.done[key(eventID, consumer)] = true
	return nil
}

func pushRefusedMsg(t *testing.T) *nats.Msg {
	t.Helper()
	ev := events.EntityAction{
		Base: events.Base{EventID: "evt-1", OccurredAt: time.Now()}, Type: events.BolOfferPushRefused,
		TenantID: "tenant-1", EntityID: "listing-1",
		Data: map[string]any{"product_id": "prod-1", "product_name": "Widget", "connection_id": "conn-1",
			"offer_id": "offer-a", "offer_ean": "2000000000015", "ean": "2000000000022", "reason": "the EAN changed"},
	}
	payload, err := json.Marshal(ev)
	require.NoError(t, err)
	return &nats.Msg{Subject: events.BolOfferPushRefused.Subject, Data: payload}
}

func TestBolPushRefusedConsumer_duplicateDeliveryIsHandledOnce(t *testing.T) {
	handler := &stubPushRefusedHandler{}
	c := consumers.NewBolPushRefusedConsumer(&rememberingProcessed{done: map[string]bool{}}, handler, &stubDLQPublisher{})

	c.Handle(pushRefusedMsg(t))
	c.Handle(pushRefusedMsg(t))

	require.Len(t, handler.refusals, 1)
	assert.Equal(t, appchannels.BolPushRefused{
		Offer: appchannels.BolRefusedOffer{ListingID: "listing-1", ConnectionID: "conn-1", OfferID: "offer-a", Reason: "the EAN changed"},
		Notice: appchannels.BolPushRefusedNotice{
			ProductID: "prod-1", ProductName: "Widget", OfferEAN: "2000000000015", EAN: "2000000000022", Reason: "the EAN changed",
		},
	}, handler.refusals[0])
	assert.Equal(t, []string{"evt-1"}, handler.eventIDs)
	assert.Equal(t, []string{"tenant-1"}, handler.tenants)
}

func TestBolPushRefusedConsumer_payloadWithoutProductIsDropped(t *testing.T) {
	handler := &stubPushRefusedHandler{}
	msg := &nats.Msg{Subject: events.BolOfferPushRefused.Subject, Data: []byte(`{"event_id":"evt-2","tenant_id":"tenant-1","data":{}}`)}

	consumers.NewBolPushRefusedConsumer(&rememberingProcessed{done: map[string]bool{}}, handler, &stubDLQPublisher{}).Handle(msg)

	assert.Empty(t, handler.refusals)
}
