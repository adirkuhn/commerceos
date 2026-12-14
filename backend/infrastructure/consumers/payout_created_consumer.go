package consumers

import (
	"context"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// payoutOrdersCompleter is application/deliveries.CompletePayoutOrdersUseCase (ISP).
type payoutOrdersCompleter interface {
	Execute(ctx context.Context, payoutID string) error
}

const PayoutCreatedConsumerName = "deliveries-payout-created"

// PayoutCreatedConsumer marks the orders of a new courier payment
// Completed. Idempotent via ProcessedEventRepository; completing is safe to
// repeat after a partial failure, so a retry finishes the rest.
type PayoutCreatedConsumer struct {
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	complete  payoutOrdersCompleter
}

func NewPayoutCreatedConsumer(processed events.ProcessedEventRepository, complete payoutOrdersCompleter, dlq dlqPublisher) *PayoutCreatedConsumer {
	return &PayoutCreatedConsumer{processed: processed, dlq: dlq, complete: complete}
}

// Name is the durable consumer name (and dedup key).
func (c *PayoutCreatedConsumer) Name() string { return PayoutCreatedConsumerName }

// Handle never panics: a malformed payload is acked and dropped, a failure
// is nacked for JetStream to redeliver (then dead-lettered).
func (c *PayoutCreatedConsumer) Handle(msg *nats.Msg) {
	name := PayoutCreatedConsumerName
	tenantID, eventID, payoutID, err := decodeEntityAction(msg.Data)
	if err != nil || payoutID == "" {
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
	if err := c.complete.Execute(ctx, payoutID); err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": complete orders of "+payoutID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, eventID, name); err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": mark processed "+eventID, err)
		return
	}
	ackOrLog(msg, name)
}
