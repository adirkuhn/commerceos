package consumers

import (
	"context"
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/domain/events"
)

// BolPushRefusedConsumerName is the processed_events key (and JetStream
// durable) of BolPushRefusedConsumer.
const BolPushRefusedConsumerName = "bol-push-refused-notice"

// bolPushRefusedNotifier is application/channels'
// NotifyBolPushRefusedUseCase narrowed to point of use.
type bolPushRefusedNotifier interface {
	Execute(ctx context.Context, n appchannels.BolPushRefusedNotice) error
}

// BolPushRefusedConsumer tells the shop about each
// channels.bol_offer.push_refused event (GitHub issue 178). Idempotent per
// EventID: a redelivered event makes no second notification.
type BolPushRefusedConsumer struct {
	processed events.ProcessedEventRepository
	notifier  bolPushRefusedNotifier
	dlq       dlqPublisher
}

func NewBolPushRefusedConsumer(processed events.ProcessedEventRepository, notifier bolPushRefusedNotifier, dlq dlqPublisher) *BolPushRefusedConsumer {
	return &BolPushRefusedConsumer{processed: processed, notifier: notifier, dlq: dlq}
}

func (c *BolPushRefusedConsumer) Handle(msg *nats.Msg) {
	var e events.EntityAction
	err := json.Unmarshal(msg.Data, &e)
	str := func(k string) string { v, _ := e.Data[k].(string); return v }
	notice := appchannels.BolPushRefusedNotice{
		ProductID: str("product_id"), ProductName: str("product_name"),
		OfferEAN: str("offer_ean"), EAN: str("ean"), Reason: str("reason"),
	}
	if err != nil || notice.ProductID == "" {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", BolPushRefusedConsumerName, err)
		ackOrLog(msg, BolPushRefusedConsumerName)
		return
	}
	handleOnce(msg, c.processed, c.dlq, e.EventID, e.TenantID, BolPushRefusedConsumerName, func(ctx context.Context) error {
		return c.notifier.Execute(ctx, notice)
	})
}
