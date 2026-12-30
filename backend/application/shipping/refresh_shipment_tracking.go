package shipping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// RefreshShipmentTrackingUseCase is the tracking timeline's "fetch more
// info from the shipping provider" button -- a staff-triggered version of
// what HandleShipmentWebhookUseCase does automatically on a webhook: ask
// the provider for this shipment's current status right now, and save
// whatever comes back as a new ShipmentStatusEvent (never just returned
// transiently) via the same applyStatusUpdate path webhook/reconciliation
// already share, so all three sources can never drift on what a status
// change actually does.
type RefreshShipmentTrackingUseCase struct {
	db              *gorm.DB
	shipmentRepo    shippingDomain.ShipmentRepository
	statusEventRepo shippingDomain.ShipmentStatusEventRepository
	connRepo        integrationsDomain.ConnectionRepository
	salesOrderRepo  omsDomain.SalesOrderRepository
	carrierFactory  integrationsDomain.CarrierClientFactory
	encSecret       string
	// carrierEvents keeps the carrier's own events (#407); nil keeps none.
	carrierEvents shippingDomain.CarrierEventRepository
}

func NewRefreshShipmentTrackingUseCase(
	db *gorm.DB,
	shipmentRepo shippingDomain.ShipmentRepository,
	statusEventRepo shippingDomain.ShipmentStatusEventRepository,
	connRepo integrationsDomain.ConnectionRepository,
	salesOrderRepo omsDomain.SalesOrderRepository,
	carrierFactory integrationsDomain.CarrierClientFactory,
	encryptionSecret string,
) *RefreshShipmentTrackingUseCase {
	return &RefreshShipmentTrackingUseCase{
		db: db, shipmentRepo: shipmentRepo, statusEventRepo: statusEventRepo, connRepo: connRepo,
		salesOrderRepo: salesOrderRepo, carrierFactory: carrierFactory, encSecret: encryptionSecret,
	}
}

func (uc *RefreshShipmentTrackingUseCase) Execute(ctx context.Context, shipmentID string) (shippingDomain.ShipmentStatusEvent, error) {
	var shipment shippingDomain.Shipment
	var conn integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.shipmentRepo.FindByID(ctx, shipmentID)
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
		return shippingDomain.ShipmentStatusEvent{}, fmt.Errorf("refreshShipmentTracking: %w", err)
	}

	client, err := buildCarrierClient(uc.carrierFactory, uc.encSecret, conn)
	if err != nil {
		return shippingDomain.ShipmentStatusEvent{}, fmt.Errorf("refreshShipmentTracking: %w", err)
	}

	tt, err := client.GetTrackTrace(ctx, shipment.ExternalShipmentID)
	if err != nil {
		return shippingDomain.ShipmentStatusEvent{}, fmt.Errorf("refreshShipmentTracking: get tracktrace: %w", err)
	}
	barcode := fetchBarcodeIfMissing(ctx, client, shipment)

	event, err := applyStatusUpdate(ctx, uc.db, uc.shipmentRepo, uc.statusEventRepo, uc.salesOrderRepo,
		shipment, tt, shippingDomain.StatusEventSourceManual, barcode, nil, statusExtras{carrierEvents: uc.carrierEvents})
	if err != nil {
		return shippingDomain.ShipmentStatusEvent{}, fmt.Errorf("refreshShipmentTracking: %w", err)
	}
	return event, nil
}

// WithCarrierEvents keeps the carrier's own events with each status it
// reads (#407).
func (uc *RefreshShipmentTrackingUseCase) WithCarrierEvents(repo shippingDomain.CarrierEventRepository) *RefreshShipmentTrackingUseCase {
	uc.carrierEvents = repo
	return uc
}
