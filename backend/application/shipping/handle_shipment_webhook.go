package shipping

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/webhooks"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// myParcelStatusChangeHook is one entry of MyParcel's shipment_status_change
// webhook payload -- `{"data":{"hooks":[{...}]}}`. Only the fields this
// codebase actually uses are modeled; MyParcel's own numeric `status` here
// isn't paired with a `status_main` string in the webhook payload itself
// (unlike the tracktrace GET response), so HandleShipmentWebhookUseCase
// treats the webhook as a "something changed, go check" trigger and calls
// GetTrackTrace for the authoritative current status rather than
// interpreting the bare numeric code -- one extra API call per event, but
// avoids guessing a numeric-status meaning that was never confirmed
// against real docs.
type myParcelStatusChangeHook struct {
	ShipmentID int64  `json:"shipment_id"`
	Status     int    `json:"status"`
	Barcode    string `json:"barcode"`
}

type myParcelWebhookPayload struct {
	Data struct {
		Hooks []myParcelStatusChangeHook `json:"hooks"`
	} `json:"data"`
}

// HandleShipmentWebhookUseCase is the MyParcel branch of the webhook cold
// path's per-topic dispatch (see application/webhooks.ProcessWebhookEventUseCase,
// which calls this after its own persist+dedupe step -- that generic
// "prove this event was received" behavior is unchanged for every other
// provider). For each shipment_id in the payload: look up the local
// Shipment, fetch its authoritative current status from MyParcel, and
// record it via applyStatusUpdate -- which (this use case always supplies a
// real outboxRepo) raises a ShipmentFulfillmentSignal event in the same
// transaction. What that means for the SalesOrder is entirely
// ApplyShipmentFulfillmentSignalUseCase's decision (see its doc), not this
// use case's -- it only reports what MyParcel said.
type HandleShipmentWebhookUseCase struct {
	db              *gorm.DB
	shipmentRepo    shippingDomain.ShipmentRepository
	statusEventRepo shippingDomain.ShipmentStatusEventRepository
	connRepo        integrationsDomain.ConnectionRepository
	salesOrderRepo  omsDomain.SalesOrderRepository
	carrierFactory  integrationsDomain.CarrierClientFactory
	encSecret       string
	outboxRepo      outbox.Repository
	// stages tells the customer each new stage of the parcel (#343); nil
	// tells none.
	stages shippingDomain.MessageStageRepository
	// carrierEvents keeps the carrier's own events (#407); nil keeps none.
	carrierEvents shippingDomain.CarrierEventRepository
}

// WithMessageStages has each status update that brings a shipment to a
// new stage raise ShipmentStageReached, once per shipment and stage (#343).
func (uc *HandleShipmentWebhookUseCase) WithMessageStages(stages shippingDomain.MessageStageRepository) *HandleShipmentWebhookUseCase {
	uc.stages = stages
	return uc
}

func NewHandleShipmentWebhookUseCase(
	db *gorm.DB,
	shipmentRepo shippingDomain.ShipmentRepository,
	statusEventRepo shippingDomain.ShipmentStatusEventRepository,
	connRepo integrationsDomain.ConnectionRepository,
	salesOrderRepo omsDomain.SalesOrderRepository,
	carrierFactory integrationsDomain.CarrierClientFactory,
	encryptionSecret string,
	outboxRepo outbox.Repository,
) *HandleShipmentWebhookUseCase {
	return &HandleShipmentWebhookUseCase{
		db: db, shipmentRepo: shipmentRepo, statusEventRepo: statusEventRepo, connRepo: connRepo,
		salesOrderRepo: salesOrderRepo, carrierFactory: carrierFactory, encSecret: encryptionSecret,
		outboxRepo: outboxRepo,
	}
}

func (uc *HandleShipmentWebhookUseCase) Execute(ctx context.Context, envelope webhooks.Envelope) error {
	var payload myParcelWebhookPayload
	if err := json.Unmarshal(envelope.RawPayload, &payload); err != nil {
		return fmt.Errorf("handleShipmentWebhook: decode payload: %w", err)
	}

	ctx = tenant.WithTenantID(ctx, envelope.TenantID)
	for _, hook := range payload.Data.Hooks {
		if err := uc.handleOne(ctx, hook); err != nil {
			return fmt.Errorf("handleShipmentWebhook: shipment %d: %w", hook.ShipmentID, err)
		}
	}
	return nil
}

func (uc *HandleShipmentWebhookUseCase) handleOne(ctx context.Context, hook myParcelStatusChangeHook) error {
	var shipment shippingDomain.Shipment
	var conn integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.shipmentRepo.FindByExternalShipmentID(ctx, strconv.FormatInt(hook.ShipmentID, 10))
		if err != nil {
			return err
		}
		shipment = *s
		c, err := uc.connRepo.FindByID(ctx, s.ConnectionID)
		if err != nil {
			return err
		}
		conn = *c
		return nil
	})
	if err != nil {
		// A shipment_id this tenant doesn't know about (never created here,
		// or a stale webhook from a since-deleted shipment) -- nothing to
		// update, not a fault worth nak-ing/retrying forever.
		return nil
	}

	client, err := buildCarrierClient(uc.carrierFactory, uc.encSecret, conn)
	if err != nil {
		return err
	}

	tt, err := client.GetTrackTrace(ctx, strconv.FormatInt(hook.ShipmentID, 10))
	if err != nil {
		return fmt.Errorf("get tracktrace: %w", err)
	}

	_, err = applyStatusUpdate(ctx, uc.db, uc.shipmentRepo, uc.statusEventRepo, uc.salesOrderRepo,
		shipment, tt, shippingDomain.StatusEventSourceWebhook, hook.Barcode, uc.outboxRepo, statusExtras{stages: uc.stages, carrierEvents: uc.carrierEvents})
	return err
}

// WithCarrierEvents keeps the carrier's own events with each status it
// reads (#407).
func (uc *HandleShipmentWebhookUseCase) WithCarrierEvents(repo shippingDomain.CarrierEventRepository) *HandleShipmentWebhookUseCase {
	uc.carrierEvents = repo
	return uc
}
