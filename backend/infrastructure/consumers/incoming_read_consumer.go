package consumers

import (
	"context"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// incomingReader is application/incomingread.Reader (ISP): it reads a
// draft's file, and returns an error only when trying again may work.
type incomingReader interface {
	Read(ctx context.Context, documentID string) error
}

const (
	IncomingReadDocumentCreatedConsumerName = "incoming-read-document-created"
	IncomingReadRequestedConsumerName       = "incoming-read-requested"
)

// IncomingReadConsumer reads a new incoming document's file, or reads one
// again when asked. One instance per subject. Idempotent via
// ProcessedEventRepository, and the reader reads only a pending draft.
type IncomingReadConsumer struct {
	name      string
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	read      incomingReader
}

// NewIncomingReadDocumentCreatedConsumer handles incoming.document.created.
func NewIncomingReadDocumentCreatedConsumer(processed events.ProcessedEventRepository, read incomingReader, dlq dlqPublisher) *IncomingReadConsumer {
	return &IncomingReadConsumer{name: IncomingReadDocumentCreatedConsumerName, processed: processed, dlq: dlq, read: read}
}

// NewIncomingReadRequestedConsumer handles incoming.document.read_requested.
func NewIncomingReadRequestedConsumer(processed events.ProcessedEventRepository, read incomingReader, dlq dlqPublisher) *IncomingReadConsumer {
	return &IncomingReadConsumer{name: IncomingReadRequestedConsumerName, processed: processed, dlq: dlq, read: read}
}

// Name is the durable consumer name (and dedup key).
func (c *IncomingReadConsumer) Name() string { return c.name }

// Handle never panics: a malformed payload is acked and dropped, a failure
// worth retrying is nacked for JetStream to redeliver (then dead-lettered).
func (c *IncomingReadConsumer) Handle(msg *nats.Msg) {
	tenantID, eventID, documentID, err := decodeEntityAction(msg.Data)
	if err != nil || documentID == "" {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", c.name, err)
		ackOrLog(msg, c.name)
		return
	}
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	done, err := c.processed.IsProcessed(ctx, eventID, c.name)
	if err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": check processed "+eventID, err)
		return
	}
	if done {
		ackOrLog(msg, c.name)
		return
	}
	if err := c.read.Read(ctx, documentID); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": read "+documentID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, eventID, c.name); err != nil {
		// safe to retry: a reading that is done is not done again
		nakOrDeadLetter(c.dlq, msg, c.name+": mark processed "+eventID, err)
		return
	}
	ackOrLog(msg, c.name)
}
