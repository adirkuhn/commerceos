package incoming

import (
	"context"
	"time"
)

// Delivery is one delivery of a purchase order: a finished scanner
// booking, with what came in. A purchase order's invoice may name the
// delivery it is for (Document.DeliveryID).
type Delivery struct {
	ID string
	// ArrivedAt is when the booking was finished.
	ArrivedAt *time.Time
	// Quantity is the units received.
	Quantity int64
	// Value is what the received units came in at (their landed cost);
	// units without a cost add nothing.
	Value int64
	// InvoiceIDs are the incoming documents that name this delivery.
	InvoiceIDs []string
}

// Deliveries lists a purchase order's finished deliveries, oldest first.
type Deliveries interface {
	ForOrder(ctx context.Context, purchaseOrderID string) ([]Delivery, error)
	// BookedWithoutDelivery are the order's booked invoices that name no
	// delivery: what they clear depends on the deliveries others name.
	BookedWithoutDelivery(ctx context.Context, purchaseOrderID string) ([]string, error)
}

// OpenDelivery is the delivery a new invoice of the order is most likely
// for: the only one no invoice names yet. Nil when that is not clear.
func OpenDelivery(all []Delivery) *string {
	var open *string
	for i := range all {
		if len(all[i].InvoiceIDs) > 0 {
			continue
		}
		if open != nil {
			return nil
		}
		open = &all[i].ID
	}
	return open
}
