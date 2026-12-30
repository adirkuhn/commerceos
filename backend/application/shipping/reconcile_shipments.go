package shipping

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ReconcileWindow is the default "no update in this long" threshold
// ReconcileShipmentsUseCase re-polls against -- mirrors the reasoning of
// channels.SyncEntityOrdersReconciliation's reconciliationWindow (self-heal
// whatever a missed/never-received webhook left stale), just shorter since
// a shipment's status changes on the order of days, not weeks.
const ReconcileWindow = 24 * time.Hour

// reconcileBatchLimit bounds one run's work -- this runs on a scheduler
// tick, not a hot path, but an unbounded scan across every stale shipment
// for a busy tenant would still be an unnecessarily large single poll.
const reconcileBatchLimit = 200

type ReconcileShipmentsResult struct {
	Checked int
	Updated int
	Errors  []string
}

// ReconcileShipmentsUseCase is the "global scheduler to process old orders
// without webhook notifications/missed notifications" the design called
// for -- re-polls MyParcel's own tracktrace for any non-terminal Shipment
// on this connection that hasn't seen a status update inside ReconcileWindow,
// self-healing whatever HandleShipmentWebhookUseCase's webhook path ever
// missed. A per-shipment failure is appended to Errors and the run
// continues -- one bad shipment must not block the rest, same
// partial-failure-tolerant convention as channels' own scheduled runners
// (see cmd/scheduler/dispatch.go's resultErr).
type ReconcileShipmentsUseCase struct {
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
func (uc *ReconcileShipmentsUseCase) WithMessageStages(stages shippingDomain.MessageStageRepository) *ReconcileShipmentsUseCase {
	uc.stages = stages
	return uc
}

func NewReconcileShipmentsUseCase(
	db *gorm.DB,
	shipmentRepo shippingDomain.ShipmentRepository,
	statusEventRepo shippingDomain.ShipmentStatusEventRepository,
	connRepo integrationsDomain.ConnectionRepository,
	salesOrderRepo omsDomain.SalesOrderRepository,
	carrierFactory integrationsDomain.CarrierClientFactory,
	encryptionSecret string,
	outboxRepo outbox.Repository,
) *ReconcileShipmentsUseCase {
	return &ReconcileShipmentsUseCase{
		db: db, shipmentRepo: shipmentRepo, statusEventRepo: statusEventRepo, connRepo: connRepo,
		salesOrderRepo: salesOrderRepo, carrierFactory: carrierFactory, encSecret: encryptionSecret,
		outboxRepo: outboxRepo,
	}
}

func (uc *ReconcileShipmentsUseCase) Execute(ctx context.Context, connectionID string) (*ReconcileShipmentsResult, error) {
	var conn integrationsDomain.Connection
	var stale []shippingDomain.Shipment
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		c, err := uc.connRepo.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		conn = *c

		all, err := uc.shipmentRepo.FindStaleNonTerminal(ctx, time.Now().Add(-ReconcileWindow), reconcileBatchLimit)
		if err != nil {
			return err
		}
		for _, s := range all {
			if s.ConnectionID == connectionID {
				stale = append(stale, s)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reconcileShipments: %w", err)
	}

	result := &ReconcileShipmentsResult{}
	if len(stale) == 0 {
		return result, nil
	}

	client, err := buildCarrierClient(uc.carrierFactory, uc.encSecret, conn)
	if err != nil {
		return nil, fmt.Errorf("reconcileShipments: %w", err)
	}

	for _, s := range stale {
		result.Checked++
		tt, err := client.GetTrackTrace(ctx, s.ExternalShipmentID)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("shipment %s: get tracktrace: %v", s.ID, err))
			continue
		}
		if tt.StatusMain == s.StatusMain && tt.StatusCode == s.Status {
			// Status genuinely unchanged -- but the barcode may still be
			// missing (see fetchBarcodeIfMissing's doc); back it in
			// directly, without a duplicate ShipmentStatusEvent (that's
			// still reserved for an actual status change).
			if barcode := fetchBarcodeIfMissing(ctx, client, s); barcode != "" {
				err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
					return uc.shipmentRepo.UpdateStatus(ctx, s.ID, tt.StatusCode, tt.StatusMain, tt.TrackingURL, barcode)
				})
				if err != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("shipment %s: backfill barcode: %v", s.ID, err))
				}
			}
			// The carrier may have a new expected delivery time (#387).
			if tt.DeliveryWindow != nil && !tt.DeliveryWindow.Same(s.DeliveryWindow) {
				err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
					return saveDeliveryWindow(ctx, uc.shipmentRepo, uc.outboxRepo, s, tt.DeliveryWindow)
				})
				if err != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("shipment %s: save delivery window: %v", s.ID, err))
				}
			}
			// The carrier may have new events under the same status, or one
			// that brings a stage (DPD "03" at 5, #406/#407).
			if uc.carrierEvents != nil {
				err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
					return recordSameStatus(ctx, uc.shipmentRepo, uc.outboxRepo,
						statusExtras{stages: uc.stages, carrierEvents: uc.carrierEvents}, s, tt, time.Now())
				})
				if err != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("shipment %s: record carrier events: %v", s.ID, err))
				}
			}
			continue // nothing else changed -- still touch nothing, just confirms it's genuinely stalled, not missed
		}
		barcode := fetchBarcodeIfMissing(ctx, client, s)
		if _, err := applyStatusUpdate(ctx, uc.db, uc.shipmentRepo, uc.statusEventRepo, uc.salesOrderRepo,
			s, tt, shippingDomain.StatusEventSourceReconciliation, barcode, uc.outboxRepo, statusExtras{stages: uc.stages, carrierEvents: uc.carrierEvents}); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("shipment %s: apply update: %v", s.ID, err))
			continue
		}
		result.Updated++
	}
	return result, nil
}

// WithCarrierEvents keeps the carrier's own events with each status it
// reads (#407).
func (uc *ReconcileShipmentsUseCase) WithCarrierEvents(repo shippingDomain.CarrierEventRepository) *ReconcileShipmentsUseCase {
	uc.carrierEvents = repo
	return uc
}
