package consumers

import (
	"context"
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// orderRuleApplier is application/orderrules.Applier (ISP): it invoices an
// order by the shop's order -> invoice rules, and returns an error only
// when nothing was made yet and trying again may work.
type orderRuleApplier interface {
	Apply(ctx context.Context, salesOrderID string) error
}

const (
	OrderRuleSalesOrderCreatedConsumerName       = "order-invoice-rules-sales-order-created"
	OrderRuleSalesOrderStatusChangedConsumerName = "order-invoice-rules-sales-order-status-changed"
)

// OrderInvoiceRuleConsumer runs the order -> invoice rules when an order is
// made (a point-of-sale sale arrives completed) or its status changes. One
// instance per subject. Idempotent via ProcessedEventRepository, and the
// rules never invoice an order twice either.
type OrderInvoiceRuleConsumer struct {
	name      string
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	decode    func(data []byte) (tenantID, eventID, orderID string, err error)
	apply     orderRuleApplier
}

// NewOrderRuleSalesOrderCreatedConsumer handles oms.sales_order.created.
func NewOrderRuleSalesOrderCreatedConsumer(processed events.ProcessedEventRepository, apply orderRuleApplier, dlq dlqPublisher) *OrderInvoiceRuleConsumer {
	return &OrderInvoiceRuleConsumer{name: OrderRuleSalesOrderCreatedConsumerName, processed: processed, dlq: dlq,
		decode: decodeEntityAction, apply: apply}
}

// NewOrderRuleSalesOrderStatusChangedConsumer handles
// oms.sales_order.status_changed.
func NewOrderRuleSalesOrderStatusChangedConsumer(processed events.ProcessedEventRepository, apply orderRuleApplier, dlq dlqPublisher) *OrderInvoiceRuleConsumer {
	return &OrderInvoiceRuleConsumer{name: OrderRuleSalesOrderStatusChangedConsumerName, processed: processed, dlq: dlq,
		decode: func(data []byte) (string, string, string, error) {
			var e events.SalesOrderStatusChanged
			err := json.Unmarshal(data, &e)
			return e.TenantID, e.EventID, e.SalesOrderID, err
		},
		apply: apply}
}

// Name is the durable consumer name (and dedup key).
func (c *OrderInvoiceRuleConsumer) Name() string { return c.name }

// Handle never panics: a malformed payload is acked and dropped, a failure
// worth retrying is nacked for JetStream to redeliver (then dead-lettered).
func (c *OrderInvoiceRuleConsumer) Handle(msg *nats.Msg) {
	tenantID, eventID, orderID, err := c.decode(msg.Data)
	if err != nil || orderID == "" {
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
	if err := c.apply.Apply(ctx, orderID); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": apply "+orderID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, eventID, c.name); err != nil {
		// safe to retry: an order already invoiced is left alone
		nakOrDeadLetter(c.dlq, msg, c.name+": mark processed "+eventID, err)
		return
	}
	ackOrLog(msg, c.name)
}
