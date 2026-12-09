package consumers

import (
	"context"
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// invoicePaymentSync is application/oms.InvoicePaymentSyncUseCase (ISP).
type invoicePaymentSync interface {
	PaymentRecorded(ctx context.Context, invoiceID string, balanceMinor int64) error
	PaymentDeleted(ctx context.Context, invoiceID string, balanceMinor int64) error
}

const (
	OrderInvoicePaymentRecordedConsumerName = "order-paid-invoice-payment-recorded"
	OrderInvoicePaymentDeletedConsumerName  = "order-paid-invoice-payment-deleted"
)

// OrderInvoicePaymentConsumer marks an order paid when the invoice made
// from it is paid in full (by hand or a bank match), and takes that back
// when a payment on it is deleted. One instance per subject. Idempotent via
// ProcessedEventRepository; the use case also leaves an order that is paid
// already alone.
type OrderInvoicePaymentConsumer struct {
	name      string
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	handle    func(ctx context.Context, invoiceID string, balanceMinor int64) error
}

// NewOrderInvoicePaymentRecordedConsumer handles invoices.payment.recorded.
func NewOrderInvoicePaymentRecordedConsumer(processed events.ProcessedEventRepository, sync invoicePaymentSync, dlq dlqPublisher) *OrderInvoicePaymentConsumer {
	return &OrderInvoicePaymentConsumer{name: OrderInvoicePaymentRecordedConsumerName, processed: processed, dlq: dlq, handle: sync.PaymentRecorded}
}

// NewOrderInvoicePaymentDeletedConsumer handles invoices.payment.deleted.
func NewOrderInvoicePaymentDeletedConsumer(processed events.ProcessedEventRepository, sync invoicePaymentSync, dlq dlqPublisher) *OrderInvoicePaymentConsumer {
	return &OrderInvoicePaymentConsumer{name: OrderInvoicePaymentDeletedConsumerName, processed: processed, dlq: dlq, handle: sync.PaymentDeleted}
}

// Name is the durable consumer name (and dedup key).
func (c *OrderInvoicePaymentConsumer) Name() string { return c.name }

// Handle never panics: a malformed payload is acked and dropped, a failure
// worth retrying is nacked for JetStream to redeliver (then dead-lettered).
func (c *OrderInvoicePaymentConsumer) Handle(msg *nats.Msg) {
	var e events.EntityAction
	err := json.Unmarshal(msg.Data, &e)
	invoiceID, _ := e.Data["invoice_id"].(string)
	balance, hasBalance := e.Data["balance_minor_units"].(float64)
	if err != nil || invoiceID == "" || !hasBalance {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", c.name, err)
		ackOrLog(msg, c.name)
		return
	}
	ctx := tenant.WithTenantID(context.Background(), e.TenantID)
	done, err := c.processed.IsProcessed(ctx, e.EventID, c.name)
	if err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": check processed "+e.EventID, err)
		return
	}
	if done {
		ackOrLog(msg, c.name)
		return
	}
	if err := c.handle(ctx, invoiceID, int64(balance)); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": invoice "+invoiceID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, e.EventID, c.name); err != nil {
		// safe to retry: an order paid (or reverted) already is left alone
		nakOrDeadLetter(c.dlq, msg, c.name+": mark processed "+e.EventID, err)
		return
	}
	ackOrLog(msg, c.name)
}
