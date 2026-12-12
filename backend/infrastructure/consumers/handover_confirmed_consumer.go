package consumers

import (
	"context"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// handoverApplier is application/shipping.ApplyHandoverUseCase (ISP).
type handoverApplier interface {
	Execute(ctx context.Context, handoverID string) error
}

const HandoverConfirmedConsumerName = "shipping-handover-confirmed"

// HandoverConfirmedConsumer carries a confirmed handover out (assign a
// courier's orders, mark the orders Shipped). Idempotent via
// ProcessedEventRepository; the applier is safe to repeat after a partial
// failure, so a retry finishes the rest.
type HandoverConfirmedConsumer struct {
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	apply     handoverApplier
}

func NewHandoverConfirmedConsumer(processed events.ProcessedEventRepository, apply handoverApplier, dlq dlqPublisher) *HandoverConfirmedConsumer {
	return &HandoverConfirmedConsumer{processed: processed, dlq: dlq, apply: apply}
}

// Name is the durable consumer name (and dedup key).
func (c *HandoverConfirmedConsumer) Name() string { return HandoverConfirmedConsumerName }

// Handle never panics: a malformed payload is acked and dropped, a failure
// is nacked for JetStream to redeliver (then dead-lettered).
func (c *HandoverConfirmedConsumer) Handle(msg *nats.Msg) {
	name := HandoverConfirmedConsumerName
	tenantID, eventID, handoverID, err := decodeEntityAction(msg.Data)
	if err != nil || handoverID == "" {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", name, err)
		ackOrLog(msg, name)
		return
	}
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	done, err := c.processed.IsProcessed(ctx, eventID, name)
	if err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": check processed "+eventID, err)
		return
	}
	if done {
		ackOrLog(msg, name)
		return
	}
	if err := c.apply.Execute(ctx, handoverID); err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": apply "+handoverID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, eventID, name); err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": mark processed "+eventID, err)
		return
	}
	ackOrLog(msg, name)
}
