package consumers_test

import (
	"errors"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
)

func TestPayoutCreatedConsumer_completesTheOrdersOncePerEvent(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{"evt-0|" + consumers.PayoutCreatedConsumerName: true}}
	apply := &stubHandoverApplier{}
	c := consumers.NewPayoutCreatedConsumer(processed, apply, &stubDLQPublisher{})

	c.Handle(entityActionMsg(t, events.DeliveryPayoutCreated.Subject, "evt-1", "p-1"))
	c.Handle(entityActionMsg(t, events.DeliveryPayoutCreated.Subject, "evt-0", "p-0"))

	assert.Equal(t, []string{"p-1"}, apply.ids, "a redelivery is not applied again")
	assert.Equal(t, []string{"tenant-1"}, apply.tenants)
	assert.Equal(t, []string{"evt-1|" + consumers.PayoutCreatedConsumerName}, processed.marked)
}

func TestPayoutCreatedConsumer_failureIsNotMarkedDone(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewPayoutCreatedConsumer(processed, &stubHandoverApplier{err: errors.New("woo down")}, &stubDLQPublisher{})
	c.Handle(entityActionMsg(t, events.DeliveryPayoutCreated.Subject, "evt-1", "p-1"))
	assert.Empty(t, processed.marked)
}

func TestPayoutCreatedConsumer_dropsABadPayload(t *testing.T) {
	apply := &stubHandoverApplier{}
	c := consumers.NewPayoutCreatedConsumer(&stubProcessedEvents{processed: map[string]bool{}}, apply, &stubDLQPublisher{})
	c.Handle(&nats.Msg{Data: []byte("{")})
	assert.Empty(t, apply.ids)
	assert.Equal(t, consumers.PayoutCreatedConsumerName, c.Name())
}
