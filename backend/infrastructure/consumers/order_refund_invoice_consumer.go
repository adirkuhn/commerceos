package consumers

import (
	"context"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// refundInvoicer is application/invoices.Service (ISP): it brings an
// order's invoice up to date with one of its refunds.
type refundInvoicer interface {
	RefundChanged(ctx context.Context, refundID string) error
}

const (
	OrderRefundCreatedInvoiceConsumerName = "invoices-order-refund-created"
	OrderRefundPaidInvoiceConsumerName    = "invoices-order-refund-paid"
)

// OrderRefundInvoiceConsumer brings an order's invoice up to date when a
// refund of the order is recorded or paid back (#295): a draft takes it
// off its lines (or is marked for review), an issued invoice it is
// recorded on gets its negative payment. One instance per subject.
// Idempotent via ProcessedEventRepository, and the use case changes
// nothing when run again.
type OrderRefundInvoiceConsumer struct {
	name      string
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	invoices  refundInvoicer
}

// NewOrderRefundCreatedInvoiceConsumer handles oms.sales_order_refund.created.
func NewOrderRefundCreatedInvoiceConsumer(processed events.ProcessedEventRepository, invoices refundInvoicer, dlq dlqPublisher) *OrderRefundInvoiceConsumer {
	return &OrderRefundInvoiceConsumer{name: OrderRefundCreatedInvoiceConsumerName, processed: processed, dlq: dlq, invoices: invoices}
}

// NewOrderRefundPaidInvoiceConsumer handles oms.sales_order_refund.paid.
func NewOrderRefundPaidInvoiceConsumer(processed events.ProcessedEventRepository, invoices refundInvoicer, dlq dlqPublisher) *OrderRefundInvoiceConsumer {
	return &OrderRefundInvoiceConsumer{name: OrderRefundPaidInvoiceConsumerName, processed: processed, dlq: dlq, invoices: invoices}
}

// Name is the durable consumer name (and dedup key).
func (c *OrderRefundInvoiceConsumer) Name() string { return c.name }

// Handle never panics: a malformed payload is acked and dropped, a failure
// is nacked for JetStream to redeliver (then dead-lettered).
func (c *OrderRefundInvoiceConsumer) Handle(msg *nats.Msg) {
	tenantID, eventID, refundID, err := decodeEntityAction(msg.Data)
	if err != nil || refundID == "" {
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
	if err := c.invoices.RefundChanged(ctx, refundID); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": refund "+refundID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, eventID, c.name); err != nil {
		// safe to retry: the invoice is up to date already
		nakOrDeadLetter(c.dlq, msg, c.name+": mark processed "+eventID, err)
		return
	}
	ackOrLog(msg, c.name)
}
