package shipping

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/tracking"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ReadCarrierEventsUseCase is a shipment's history as its carrier tells
// it (#407), read when someone opens the shipment. MyParcel sends no
// webhook for an event that keeps the status (DPD 5 -> "03" -> 5), so
// opening the shipment asks the carrier first when it is due
// (Shipment.CarrierEventsDue), with the same effect as a poll: a changed
// status is applied, told and recorded; the same status still keeps the
// new events and the stage an event brings. The carrier failing never
// fails the opening: what is stored is shown.
type ReadCarrierEventsUseCase struct {
	db              *gorm.DB
	shipmentRepo    shippingDomain.ShipmentRepository
	statusEventRepo shippingDomain.ShipmentStatusEventRepository
	connRepo        integrationsDomain.ConnectionRepository
	salesOrderRepo  omsDomain.SalesOrderRepository
	carrierFactory  integrationsDomain.CarrierClientFactory
	encSecret       string
	outboxRepo      outbox.Repository
	extras          statusExtras
	now             func() time.Time
}

func NewReadCarrierEventsUseCase(
	db *gorm.DB,
	shipmentRepo shippingDomain.ShipmentRepository,
	statusEventRepo shippingDomain.ShipmentStatusEventRepository,
	connRepo integrationsDomain.ConnectionRepository,
	salesOrderRepo omsDomain.SalesOrderRepository,
	carrierFactory integrationsDomain.CarrierClientFactory,
	encryptionSecret string,
	outboxRepo outbox.Repository,
	stages shippingDomain.MessageStageRepository,
	carrierEvents shippingDomain.CarrierEventRepository,
) *ReadCarrierEventsUseCase {
	return &ReadCarrierEventsUseCase{
		db: db, shipmentRepo: shipmentRepo, statusEventRepo: statusEventRepo, connRepo: connRepo,
		salesOrderRepo: salesOrderRepo, carrierFactory: carrierFactory, encSecret: encryptionSecret,
		outboxRepo: outboxRepo, extras: statusExtras{stages: stages, carrierEvents: carrierEvents}, now: time.Now,
	}
}

// WithClock sets the use case's clock (tests).
func (uc *ReadCarrierEventsUseCase) WithClock(now func() time.Time) *ReadCarrierEventsUseCase {
	uc.now = now
	return uc
}

// Execute is the shipment's carrier events, newest first;
// ErrShipmentNotFound for a shipment this tenant does not have.
func (uc *ReadCarrierEventsUseCase) Execute(ctx context.Context, shipmentID string) ([]tracking.Event, error) {
	var shipment shippingDomain.Shipment
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.shipmentRepo.FindByID(ctx, shipmentID)
		if err != nil {
			return err
		}
		shipment = *s
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("readCarrierEvents: %w", err)
	}
	if shipment.CarrierEventsDue(uc.now()) {
		if err := uc.read(ctx, shipment); err != nil {
			log.Printf("readCarrierEvents: shipment %s: %v", shipment.ID, err)
		}
	}
	var out []tracking.Event
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.extras.carrierEvents.ListByShipmentID(ctx, shipment.ID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("readCarrierEvents: %w", err)
	}
	return out, nil
}

// read asks the carrier and applies its answer as a poll would.
func (uc *ReadCarrierEventsUseCase) read(ctx context.Context, shipment shippingDomain.Shipment) error {
	var conn integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		c, err := uc.connRepo.FindByID(ctx, shipment.ConnectionID)
		if err != nil {
			return err
		}
		conn = *c
		return nil
	})
	if err != nil {
		return err
	}
	client, err := buildCarrierClient(uc.carrierFactory, uc.encSecret, conn)
	if err != nil {
		return err
	}
	tt, err := client.GetTrackTrace(ctx, shipment.ExternalShipmentID)
	if errors.Is(err, integrationsDomain.ErrCarrierOperationNotSupported) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get tracktrace: %w", err)
	}
	if tt.StatusCode == shipment.Status && tt.StatusMain == shipment.StatusMain {
		return tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
			return recordSameStatus(ctx, uc.shipmentRepo, uc.outboxRepo, uc.extras, shipment, tt, uc.now())
		})
	}
	_, err = applyStatusUpdate(ctx, uc.db, uc.shipmentRepo, uc.statusEventRepo, uc.salesOrderRepo,
		shipment, tt, shippingDomain.StatusEventSourceReconciliation, fetchBarcodeIfMissing(ctx, client, shipment), uc.outboxRepo, uc.extras)
	return err
}
