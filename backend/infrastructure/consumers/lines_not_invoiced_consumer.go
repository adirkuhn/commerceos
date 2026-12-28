package consumers

import (
	"context"
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/events"
)

// LinesNotInvoicedConsumerName is the processed_events key (and JetStream
// durable) of LinesNotInvoicedConsumer.
const LinesNotInvoicedConsumerName = "invoices-lines-not-invoiced-notice"

// linesNotInvoicedNotifier is application/invoices'
// NotifyLinesNotInvoicedUseCase narrowed to point of use.
type linesNotInvoicedNotifier interface {
	Execute(ctx context.Context, l appinvoices.LinesNotInvoiced) error
}

// LinesNotInvoicedConsumer tells the shop of each
// invoices.invoice.lines_not_invoiced event (#337): items added to an
// order after its invoice was issued are on no document. Idempotent per
// EventID; a failure is redelivered, then dead-lettered.
type LinesNotInvoicedConsumer struct {
	processed events.ProcessedEventRepository
	notifier  linesNotInvoicedNotifier
	dlq       dlqPublisher
}

func NewLinesNotInvoicedConsumer(processed events.ProcessedEventRepository, notifier linesNotInvoicedNotifier, dlq dlqPublisher) *LinesNotInvoicedConsumer {
	return &LinesNotInvoicedConsumer{processed: processed, notifier: notifier, dlq: dlq}
}

func (c *LinesNotInvoicedConsumer) Handle(msg *nats.Msg) {
	var e events.EntityAction
	err := json.Unmarshal(msg.Data, &e)
	orderID, _ := e.Data["sales_order_id"].(string)
	number, _ := e.Data["order_number"].(string)
	if err != nil || orderID == "" {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", LinesNotInvoicedConsumerName, err)
		ackOrLog(msg, LinesNotInvoicedConsumerName)
		return
	}
	var items []string
	if list, ok := e.Data["items"].([]any); ok {
		for _, it := range list {
			if name, ok := it.(string); ok {
				items = append(items, name)
			}
		}
	}
	handleOnce(msg, c.processed, c.dlq, e.EventID, e.TenantID, LinesNotInvoicedConsumerName, func(ctx context.Context) error {
		return c.notifier.Execute(ctx, appinvoices.LinesNotInvoiced{SalesOrderID: orderID, OrderNumber: number, Items: items})
	})
}
