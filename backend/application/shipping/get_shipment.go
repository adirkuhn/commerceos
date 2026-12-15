package shipping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Narrow ports (ISP): the repositories satisfy them structurally.
type shipmentFinder interface {
	FindByID(ctx context.Context, id string) (*shippingDomain.Shipment, error)
}
type carrierOverrideFinder interface {
	FindByConnectionAndCarrier(ctx context.Context, connectionID string, carrier shippingDomain.Carrier) (*shippingDomain.ShippingCarrierOverride, error)
}

// GetShipmentUseCase reads one shipment with its best tracking link, for
// its hover card and its short link. Read-only: no event.
type GetShipmentUseCase struct {
	db        *gorm.DB
	shipments shipmentFinder
	overrides carrierOverrideFinder
}

func NewGetShipmentUseCase(db *gorm.DB, shipments shipmentFinder, overrides carrierOverrideFinder) *GetShipmentUseCase {
	return &GetShipmentUseCase{db: db, shipments: shipments, overrides: overrides}
}

// Execute returns shippingDomain.ErrShipmentNotFound for an unknown shipment.
func (uc *GetShipmentUseCase) Execute(ctx context.Context, id string) (*shippingDomain.Shipment, error) {
	var out *shippingDomain.Shipment
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.shipments.FindByID(ctx, id)
		if err != nil {
			return err
		}
		if err := applyCarrierTrackingURL(ctx, uc.overrides, s); err != nil {
			return err
		}
		out = s
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("getShipment: %w", err)
	}
	return out, nil
}

// applyCarrierTrackingURL swaps a shipment's tracking link for the one the
// connection's carrier override builds, when it has a template; otherwise
// the link the carrier gave stays.
func applyCarrierTrackingURL(ctx context.Context, overrides carrierOverrideFinder, s *shippingDomain.Shipment) error {
	override, err := overrides.FindByConnectionAndCarrier(ctx, s.ConnectionID, s.Carrier)
	if err != nil || override == nil {
		return err
	}
	if link := shippingDomain.BuildCarrierTrackingURL(override.TrackingURLTemplate, s.Barcode, s.RecipientPostalCode); link != "" {
		s.TrackingURL = link
	}
	return nil
}
