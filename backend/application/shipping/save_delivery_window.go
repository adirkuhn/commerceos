package shipping

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/outbox"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

// saveDeliveryWindow stores w, the expected delivery time a tracktrace
// came with (#387), on shipment when it is new or changed, and records the
// change -- in the caller's transaction. No window keeps the last one
// known: a later status rarely repeats it. Nothing is saved without an
// outbox (the staff refresh and the historical backfill, which record no
// events): the next webhook or poll brings the window again.
func saveDeliveryWindow(ctx context.Context, repo shippingDomain.ShipmentRepository, outboxRepo outbox.Repository,
	shipment shippingDomain.Shipment, w *deliverywindow.Window) error {
	if w == nil || outboxRepo == nil || w.Same(shipment.DeliveryWindow) {
		return nil
	}
	if err := repo.SaveDeliveryWindow(ctx, shipment.ID, *w); err != nil {
		return err
	}
	var before deliverywindow.Window
	if shipment.DeliveryWindow != nil {
		before = *shipment.DeliveryWindow
	}
	return eventrecord.Record(ctx, outboxRepo, events.ShipmentDeliveryWindowChanged, shipment.ID,
		eventrecord.Data{"sales_order_id": shipment.SalesOrderID},
		eventrecord.NewChanges().
			Set("delivery_window_start", windowTime(before.Start), windowTime(w.Start)).
			Set("delivery_window_end", windowTime(before.End), windowTime(w.End)).
			Set("delivery_window_type", string(before.Kind), string(w.Kind)))
}

// windowTime is t for an event, "" when unknown.
func windowTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
