package consumers

import (
	"context"
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// orderLineInvoicer is application/invoices.Service (ISP): it brings an
// order's draft invoice up to date with a line added to the order.
type orderLineInvoicer interface {
	OrderLineAdded(ctx context.Context, salesOrderID, lineItemID string) error
}

const OrderLineAddedInvoiceConsumerName = "invoices-order-line-added"

// OrderLineInvoiceConsumer handles oms.sales_order_line_item.added: an item
// added while picking or packing goes on the order's draft invoice (#335).
// Idempotent via ProcessedEventRepository, and the use case changes
// nothing new when run again.
type OrderLineInvoiceConsumer struct {
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	invoices  orderLineInvoicer
}

func NewOrderLineInvoiceConsumer(processed events.ProcessedEventRepository, invoices orderLineInvoicer, dlq dlqPublisher) *OrderLineInvoiceConsumer {
	return &OrderLineInvoiceConsumer{processed: processed, dlq: dlq, invoices: invoices}
}

// Name is the durable consumer name (and dedup key).
func (c *OrderLineInvoiceConsumer) Name() string { return OrderLineAddedInvoiceConsumerName }

// Handle never panics: a malformed payload is acked and dropped, a failure
// is nacked for JetStream to redeliver (then dead-lettered).
func (c *OrderLineInvoiceConsumer) Handle(msg *nats.Msg) {
	var e events.EntityAction
	err := json.Unmarshal(msg.Data, &e)
	orderID, _ := e.Data["sales_order_id"].(string)
	if err != nil || orderID == "" || e.EntityID == "" {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", c.Name(), err)
		ackOrLog(msg, c.Name())
		return
	}
	ctx := tenant.WithTenantID(context.Background(), e.TenantID)
	done, err := c.processed.IsProcessed(ctx, e.EventID, c.Name())
	if err != nil {
		nakOrDeadLetter(c.dlq, msg, c.Name()+": check processed "+e.EventID, err)
		return
	}
	if done {
		ackOrLog(msg, c.Name())
		return
	}
	if err := c.invoices.OrderLineAdded(ctx, orderID, e.EntityID); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.Name()+": order "+orderID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, e.EventID, c.Name()); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.Name()+": mark processed "+e.EventID, err)
		return
	}
	ackOrLog(msg, c.Name())
}
