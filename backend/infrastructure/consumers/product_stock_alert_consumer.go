package consumers

import (
	"context"
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// productStockWatcher is application/inventory.WatchProductStockUseCase.
type productStockWatcher interface {
	Execute(ctx context.Context, skuID string) error
}

const productStockAlertConsumerName = "inventory-stock-changed-stock-alerts"

// ProductStockAlertConsumer reacts to inventory.stock.changed by checking
// whether the SKU's product just ran low or out of stock (#341). Its own
// consumer name keeps dedup independent of the other consumers of the
// subject; an alert already told is never told again either way (the
// product's standing is kept).
type ProductStockAlertConsumer struct {
	processed events.ProcessedEventRepository
	watcher   productStockWatcher
	dlq       dlqPublisher
}

func NewProductStockAlertConsumer(processed events.ProcessedEventRepository, watcher productStockWatcher, dlq dlqPublisher) *ProductStockAlertConsumer {
	return &ProductStockAlertConsumer{processed: processed, watcher: watcher, dlq: dlq}
}

// Handle is the NATS message handler -- same ack/nack contract as
// InventoryStockChangedConsumer.Handle.
func (c *ProductStockAlertConsumer) Handle(msg *nats.Msg) {
	var event events.InventoryStockChanged
	if err := json.Unmarshal(msg.Data, &event); err != nil {
		log.Printf("productStockAlertConsumer: invalid payload, dropping (not retryable): %v", err)
		ackOrLog(msg, "productStockAlertConsumer")
		return
	}

	ctx := tenant.WithTenantID(context.Background(), event.TenantID)

	alreadyDone, err := c.processed.IsProcessed(ctx, event.EventID, productStockAlertConsumerName)
	if err != nil {
		nakOrDeadLetter(c.dlq, msg, "productStockAlertConsumer: check processed "+event.EventID, err)
		return
	}
	if alreadyDone {
		ackOrLog(msg, "productStockAlertConsumer")
		return
	}

	if err := c.watcher.Execute(ctx, event.SKUID); err != nil {
		nakOrDeadLetter(c.dlq, msg, "productStockAlertConsumer: check sku "+event.SKUID, err)
		return
	}

	if err := c.processed.MarkProcessed(ctx, event.EventID, productStockAlertConsumerName); err != nil {
		// safe to retry: the product's standing is already recorded, so
		// the same change is not told again
		nakOrDeadLetter(c.dlq, msg, "productStockAlertConsumer: mark processed "+event.EventID, err)
		return
	}

	ackOrLog(msg, "productStockAlertConsumer")
}
