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

type stubIncomingReader struct {
	docs, tenants []string
	err           error
}

func (s *stubIncomingReader) Read(ctx context.Context, id string) error {
	s.docs = append(s.docs, id)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return s.err
}

func TestIncomingReadConsumers_readOncePerEvent(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	read := &stubIncomingReader{}
	created := consumers.NewIncomingReadDocumentCreatedConsumer(processed, read, &stubDLQPublisher{})
	again := consumers.NewIncomingReadRequestedConsumer(processed, read, &stubDLQPublisher{})

	created.Handle(entityActionMsg(t, events.IncomingDocumentCreated.Subject, "evt-1", "doc-1"))
	again.Handle(entityActionMsg(t, events.IncomingDocumentReadRequested.Subject, "evt-2", "doc-1"))

	assert.Equal(t, []string{"doc-1", "doc-1"}, read.docs)
	assert.Equal(t, []string{"tenant-1", "tenant-1"}, read.tenants)
	assert.Equal(t, []string{"evt-1|" + consumers.IncomingReadDocumentCreatedConsumerName, "evt-2|" + consumers.IncomingReadRequestedConsumerName}, processed.marked)
}

func TestIncomingReadConsumer_failureIsNotMarkedDone(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewIncomingReadRequestedConsumer(processed, &stubIncomingReader{err: errors.New("db down")}, &stubDLQPublisher{})
	c.Handle(entityActionMsg(t, events.IncomingDocumentReadRequested.Subject, "evt-1", "doc-1"))
	assert.Empty(t, processed.marked)
}

func TestIncomingReadConsumer_dropsABadPayload(t *testing.T) {
	read := &stubIncomingReader{}
	consumers.NewIncomingReadDocumentCreatedConsumer(&stubProcessedEvents{processed: map[string]bool{}}, read, &stubDLQPublisher{}).Handle(&nats.Msg{Data: []byte("{")})
	assert.Empty(t, read.docs)
}
