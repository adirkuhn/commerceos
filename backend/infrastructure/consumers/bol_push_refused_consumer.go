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

// bolPushRefusedHandler is application/channels'
// HandleBolPushRefusedUseCase narrowed to point of use.
type bolPushRefusedHandler interface {
	Execute(ctx context.Context, eventID string, r appchannels.BolPushRefused) error
}

// BolPushRefusedConsumer acts on each channels.bol_offer.push_refused
// event (GitHub issue 178): the old offer is set to stock 0 and the shop
// is told. A failure is redelivered with the usual backoff, then
// dead-lettered; idempotent per EventID.
type BolPushRefusedConsumer struct {
	processed events.ProcessedEventRepository
	handler   bolPushRefusedHandler
	dlq       dlqPublisher
}

func NewBolPushRefusedConsumer(processed events.ProcessedEventRepository, handler bolPushRefusedHandler, dlq dlqPublisher) *BolPushRefusedConsumer {
	return &BolPushRefusedConsumer{processed: processed, handler: handler, dlq: dlq}
}

func (c *BolPushRefusedConsumer) Handle(msg *nats.Msg) {
	var e events.EntityAction
	err := json.Unmarshal(msg.Data, &e)
	str := func(k string) string { v, _ := e.Data[k].(string); return v }
	refused := appchannels.BolPushRefused{
		Offer: appchannels.BolRefusedOffer{
			ListingID: e.EntityID, ConnectionID: str("connection_id"), OfferID: str("offer_id"), Reason: str("reason"),
		},
		Notice: appchannels.BolPushRefusedNotice{
			ProductID: str("product_id"), ProductName: str("product_name"),
			OfferEAN: str("offer_ean"), EAN: str("ean"), Reason: str("reason"),
		},
	}
	if err != nil || refused.Notice.ProductID == "" || refused.Offer.ListingID == "" {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", BolPushRefusedConsumerName, err)
		ackOrLog(msg, BolPushRefusedConsumerName)
		return
	}
	handleOnce(msg, c.processed, c.dlq, e.EventID, e.TenantID, BolPushRefusedConsumerName, func(ctx context.Context) error {
		return c.handler.Execute(ctx, e.EventID, refused)
	})
}
