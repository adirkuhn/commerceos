package consumers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubHandoverApplier struct {
	ids, tenants []string
	err          error
}

func (s *stubHandoverApplier) Execute(ctx context.Context, id string) error {
	s.ids = append(s.ids, id)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return s.err
}

func TestHandoverConfirmedConsumer_appliesOncePerEvent(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{"evt-0|" + consumers.HandoverConfirmedConsumerName: true}}
	apply := &stubHandoverApplier{}
	c := consumers.NewHandoverConfirmedConsumer(processed, apply, &stubDLQPublisher{})

	c.Handle(entityActionMsg(t, events.HandoverConfirmed.Subject, "evt-1", "ho-1"))
	c.Handle(entityActionMsg(t, events.HandoverConfirmed.Subject, "evt-0", "ho-0"))

	assert.Equal(t, []string{"ho-1"}, apply.ids, "a redelivery is not applied again")
	assert.Equal(t, []string{"tenant-1"}, apply.tenants)
	assert.Equal(t, []string{"evt-1|" + consumers.HandoverConfirmedConsumerName}, processed.marked)
}

func TestHandoverConfirmedConsumer_failureIsNotMarkedDone(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewHandoverConfirmedConsumer(processed, &stubHandoverApplier{err: errors.New("db down")}, &stubDLQPublisher{})
	c.Handle(entityActionMsg(t, events.HandoverConfirmed.Subject, "evt-1", "ho-1"))
	assert.Empty(t, processed.marked)
}

func TestHandoverConfirmedConsumer_dropsABadPayload(t *testing.T) {
	apply := &stubHandoverApplier{}
	c := consumers.NewHandoverConfirmedConsumer(&stubProcessedEvents{processed: map[string]bool{}}, apply, &stubDLQPublisher{})
	c.Handle(&nats.Msg{Data: []byte("{")})
	assert.Empty(t, apply.ids)
	assert.Equal(t, consumers.HandoverConfirmedConsumerName, c.Name())
}
