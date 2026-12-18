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

type stubPushRefusedNotifier struct {
	notices []appchannels.BolPushRefusedNotice
	tenants []string
}

func (s *stubPushRefusedNotifier) Execute(ctx context.Context, n appchannels.BolPushRefusedNotice) error {
	s.notices = append(s.notices, n)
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

func TestBolPushRefusedConsumer_duplicateDeliveryNotifiesOnce(t *testing.T) {
	notifier := &stubPushRefusedNotifier{}
	c := consumers.NewBolPushRefusedConsumer(&rememberingProcessed{done: map[string]bool{}}, notifier, &stubDLQPublisher{})

	c.Handle(pushRefusedMsg(t))
	c.Handle(pushRefusedMsg(t))

	require.Len(t, notifier.notices, 1)
	assert.Equal(t, appchannels.BolPushRefusedNotice{
		ProductID: "prod-1", ProductName: "Widget", OfferEAN: "2000000000015", EAN: "2000000000022", Reason: "the EAN changed",
	}, notifier.notices[0])
	assert.Equal(t, []string{"tenant-1"}, notifier.tenants)
}

func TestBolPushRefusedConsumer_payloadWithoutProductIsDropped(t *testing.T) {
	notifier := &stubPushRefusedNotifier{}
	msg := &nats.Msg{Subject: events.BolOfferPushRefused.Subject, Data: []byte(`{"event_id":"evt-2","tenant_id":"tenant-1","data":{}}`)}

	consumers.NewBolPushRefusedConsumer(&rememberingProcessed{done: map[string]bool{}}, notifier, &stubDLQPublisher{}).Handle(msg)

	assert.Empty(t, notifier.notices)
}
