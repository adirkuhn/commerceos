package consumers

import (
	"context"
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// orderLanguageFiller is application/customers.CustomerLanguageUseCase
// narrowed to point of use: it fills in an order's customer's language
// when the customer has none.
type orderLanguageFiller interface {
	FromOrder(ctx context.Context, customerID, orderID, language string) error
}

const (
	CustomerLanguageSalesOrderCreatedConsumerName = "customer-language-sales-order-created"
	CustomerLanguageOrderImportedConsumerName     = "customer-language-order-imported"
	// CustomerLanguageOrderLanguageChangedConsumerName: a language the
	// customer chose for an order in the shop later (#386).
	CustomerLanguageOrderLanguageChangedConsumerName = "customer-language-order-language-changed"
)

// CustomerOrderLanguageConsumer gives an order's customer the language the
// order is in (#297), unless staff set theirs by hand (#386): an order made
// here (oms.sales_order.created, e.g. the storefront's checkout), imported
// from a channel (channels.order.imported), or whose language the customer
// changed in the shop later (oms.sales_order.language_changed). Each names
// the customer and language in its data. One instance per subject.
// Idempotent via ProcessedEventRepository, and the same language again
// changes nothing.
type CustomerOrderLanguageConsumer struct {
	name      string
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	fill      orderLanguageFiller
}

func NewCustomerLanguageSalesOrderCreatedConsumer(processed events.ProcessedEventRepository, fill orderLanguageFiller, dlq dlqPublisher) *CustomerOrderLanguageConsumer {
	return &CustomerOrderLanguageConsumer{name: CustomerLanguageSalesOrderCreatedConsumerName, processed: processed, dlq: dlq, fill: fill}
}

func NewCustomerLanguageOrderImportedConsumer(processed events.ProcessedEventRepository, fill orderLanguageFiller, dlq dlqPublisher) *CustomerOrderLanguageConsumer {
	return &CustomerOrderLanguageConsumer{name: CustomerLanguageOrderImportedConsumerName, processed: processed, dlq: dlq, fill: fill}
}

func NewCustomerLanguageOrderLanguageChangedConsumer(processed events.ProcessedEventRepository, fill orderLanguageFiller, dlq dlqPublisher) *CustomerOrderLanguageConsumer {
	return &CustomerOrderLanguageConsumer{name: CustomerLanguageOrderLanguageChangedConsumerName, processed: processed, dlq: dlq, fill: fill}
}

// Name is the durable consumer name (and dedup key).
func (c *CustomerOrderLanguageConsumer) Name() string { return c.name }

// Handle never panics: a malformed payload is acked and dropped, a failure
// worth retrying is nacked for JetStream to redeliver (then dead-lettered).
func (c *CustomerOrderLanguageConsumer) Handle(msg *nats.Msg) {
	var e events.EntityAction
	if err := json.Unmarshal(msg.Data, &e); err != nil || e.EntityID == "" {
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
	customerID, _ := e.Data["customer_id"].(string)
	language, _ := e.Data["language"].(string)
	if err := c.fill.FromOrder(ctx, customerID, e.EntityID, language); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": fill language from "+e.EntityID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, e.EventID, c.name); err != nil {
		// safe to retry: a filled language is not filled again
		nakOrDeadLetter(c.dlq, msg, c.name+": mark processed "+e.EventID, err)
		return
	}
	ackOrLog(msg, c.name)
}

// messageLanguageRememberer is application/customers.CustomerLanguageUseCase
// narrowed to point of use: it makes a message's language the customer's.
type messageLanguageRememberer interface {
	RememberFromMessage(ctx context.Context, customerID, orderID, language string) error
}

const CustomerLanguageItemsChangedConsumerName = "customer-language-items-changed"

// CustomerMessageLanguageConsumer makes the language staff chose for the
// packing changes message the customer's own when they asked to remember
// it (oms.sales_order.items_changed with remember_language, #297 part 4).
// Idempotent via ProcessedEventRepository, and setting the same language
// again changes nothing.
type CustomerMessageLanguageConsumer struct {
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	remember  messageLanguageRememberer
}

func NewCustomerMessageLanguageConsumer(processed events.ProcessedEventRepository, remember messageLanguageRememberer, dlq dlqPublisher) *CustomerMessageLanguageConsumer {
	return &CustomerMessageLanguageConsumer{processed: processed, dlq: dlq, remember: remember}
}

// Name is the durable consumer name (and dedup key).
func (c *CustomerMessageLanguageConsumer) Name() string {
	return CustomerLanguageItemsChangedConsumerName
}

func (c *CustomerMessageLanguageConsumer) Handle(msg *nats.Msg) {
	name := c.Name()
	var e events.EntityAction
	if err := json.Unmarshal(msg.Data, &e); err != nil || e.EntityID == "" {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", name, err)
		ackOrLog(msg, name)
		return
	}
	if remember, _ := e.Data["remember_language"].(bool); !remember {
		ackOrLog(msg, name)
		return
	}
	ctx := tenant.WithTenantID(context.Background(), e.TenantID)
	done, err := c.processed.IsProcessed(ctx, e.EventID, name)
	if err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": check processed "+e.EventID, err)
		return
	}
	if done {
		ackOrLog(msg, name)
		return
	}
	customerID, _ := e.Data["customer_id"].(string)
	language, _ := e.Data["message_language"].(string)
	if err := c.remember.RememberFromMessage(ctx, customerID, e.EntityID, language); err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": remember language for "+e.EntityID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, e.EventID, name); err != nil {
		nakOrDeadLetter(c.dlq, msg, name+": mark processed "+e.EventID, err)
		return
	}
	ackOrLog(msg, name)
}
