package oms

import (
	"context"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type orderLabelsReader interface {
	Execute(ctx context.Context, salesOrderIDs []string) (map[string]shippingDomain.Shipment, error)
}

// packedLabelsFromShipping gives the Packed tab each order's current label
// through the shipping module's use case.
type packedLabelsFromShipping struct{ labels orderLabelsReader }

func (p packedLabelsFromShipping) LabelsFor(ctx context.Context, salesOrderIDs []string) (map[string]appoms.PackedLabel, error) {
	shipments, err := p.labels.Execute(ctx, salesOrderIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]appoms.PackedLabel, len(shipments))
	for orderID, s := range shipments {
		out[orderID] = appoms.PackedLabel{ShipmentID: s.ID, Carrier: int(s.Carrier), Barcode: s.Barcode, TrackingURL: s.TrackingURL}
	}
	return out, nil
}
