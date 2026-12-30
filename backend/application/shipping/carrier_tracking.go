package shipping

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/outbox"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/tracking"
)

// statusExtras are what a status update does besides the status itself:
// tell the customer a new stage (#343) and keep the carrier's own events
// (#407). Either nil does none of it.
type statusExtras struct {
	stages        shippingDomain.MessageStageRepository
	carrierEvents shippingDomain.CarrierEventRepository
}

// recordCarrierTracking keeps what the carrier told with tt, in the
// caller's transaction: its events, each once, when they were read, and
// the pickup point. Without carrierEvents no events are kept; without an
// outbox no pickup point (it records an event).
func recordCarrierTracking(ctx context.Context, shipmentRepo shippingDomain.ShipmentRepository,
	carrierEvents shippingDomain.CarrierEventRepository, outboxRepo outbox.Repository,
	shipment shippingDomain.Shipment, tt integrationsDomain.TrackTraceResult, now time.Time) error {
	if carrierEvents != nil {
		if err := carrierEvents.AddNew(ctx, shipment.ID, tt.CarrierEvents); err != nil {
			return err
		}
		if err := shipmentRepo.MarkCarrierEventsRead(ctx, shipment.ID, now); err != nil {
			return err
		}
	}
	return savePickupPoint(ctx, shipmentRepo, outboxRepo, shipment, tt)
}

// savePickupPoint stores the pickup point tt names (only at status 8 with
// a full address: never a sorting centre) when it is new or changed, and
// records the change. It is saved before the stage is told: "Ready at the
// pickup point" reads it.
func savePickupPoint(ctx context.Context, repo shippingDomain.ShipmentRepository, outboxRepo outbox.Repository,
	shipment shippingDomain.Shipment, tt integrationsDomain.TrackTraceResult) error {
	if outboxRepo == nil {
		return nil
	}
	p, ok := tracking.PickupPointOf(tt.StatusCode, tt.Location)
	if !ok || p.Same(shipment.PickupPoint) {
		return nil
	}
	if err := repo.SavePickupPoint(ctx, shipment.ID, p); err != nil {
		return err
	}
	var before tracking.Address
	beforeLine := ""
	if shipment.PickupPoint != nil {
		before, beforeLine = *shipment.PickupPoint, shipment.PickupPoint.Line()
	}
	return eventrecord.Record(ctx, outboxRepo, events.ShipmentPickupPointChanged, shipment.ID,
		eventrecord.Data{"sales_order_id": shipment.SalesOrderID},
		eventrecord.NewChanges().
			Set("pickup_point_name", before.Name, p.Name).
			Set("pickup_point_address", beforeLine, p.Line()))
}

// recordSameStatus is a read that found the status it already had: the
// carrier may still have new events, a pickup point, or an event that
// brings a stage under the same status (DPD "03" at 5, #406). In the
// caller's transaction.
func recordSameStatus(ctx context.Context, shipmentRepo shippingDomain.ShipmentRepository, outboxRepo outbox.Repository,
	extras statusExtras, shipment shippingDomain.Shipment, tt integrationsDomain.TrackTraceResult, now time.Time) error {
	if err := recordCarrierTracking(ctx, shipmentRepo, extras.carrierEvents, outboxRepo, shipment, tt, now); err != nil {
		return err
	}
	if outboxRepo == nil {
		return nil
	}
	return tellStage(ctx, extras.stages, outboxRepo, shipment.ID, shipment.SalesOrderID, shipment.Carrier, tt)
}
