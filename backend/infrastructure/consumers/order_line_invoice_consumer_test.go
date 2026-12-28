package consumers_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubOrderLineInvoicer struct {
	calls []string
	err   error
}

func (s *stubOrderLineInvoicer) OrderLineAdded(ctx context.Context, orderID, lineID string) error {
	s.calls = append(s.calls, tenant.IDFromContext(ctx)+":"+orderID+":"+lineID)
	return s.err
}

func lineAddedMsg(t *testing.T, eventID string, data map[string]any) *nats.Msg {
	t.Helper()
	payload, err := json.Marshal(events.EntityAction{Base: events.Base{EventID: eventID, OccurredAt: time.Now()}, TenantID: "tenant-1", EntityID: "li-c", Data: data})
	require.NoError(t, err)
	return &nats.Msg{Subject: events.SalesOrderLineItemAdded.Subject, Data: payload}
}

func TestOrderLineInvoiceConsumer_bringsTheDraftUpToDateOncePerEvent(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{key("evt-0", consumers.OrderLineAddedInvoiceConsumerName): true}}
	invoicer := &stubOrderLineInvoicer{}
	c := consumers.NewOrderLineInvoiceConsumer(processed, invoicer, &stubDLQPublisher{})

	c.Handle(lineAddedMsg(t, "evt-1", map[string]any{"sales_order_id": "so-1"}))
	c.Handle(lineAddedMsg(t, "evt-0", map[string]any{"sales_order_id": "so-1"}))

	assert.Equal(t, consumers.OrderLineAddedInvoiceConsumerName, c.Name())
	assert.Equal(t, []string{"tenant-1:so-1:li-c"}, invoicer.calls, "a redelivery is not handled again")
	assert.Equal(t, []string{key("evt-1", c.Name())}, processed.marked)
}

func TestOrderLineInvoiceConsumer_aFailureIsRetriedABadPayloadDropped(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	failing := consumers.NewOrderLineInvoiceConsumer(processed, &stubOrderLineInvoicer{err: errors.New("db down")}, &stubDLQPublisher{})
	failing.Handle(lineAddedMsg(t, "evt-1", map[string]any{"sales_order_id": "so-1"}))
	assert.Empty(t, processed.marked)

	invoicer := &stubOrderLineInvoicer{}
	c := consumers.NewOrderLineInvoiceConsumer(processed, invoicer, &stubDLQPublisher{})
	c.Handle(&nats.Msg{Data: []byte("{")})
	c.Handle(lineAddedMsg(t, "evt-2", nil))
	assert.Empty(t, invoicer.calls)
}
