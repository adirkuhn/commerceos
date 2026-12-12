package shipping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type ConfirmHandoverInput struct {
	Handler     string
	ShipmentIDs []string
	UserID      string
}

// ConfirmHandoverUseCase stores a handover and raises
// shipping.handover.confirmed in the same transaction. Every package is
// re-checked here (the scan's check may be stale), and the handover_items
// unique index keeps a package from going out twice. Assigning the orders
// to the courier and marking them Shipped happens when the event is
// handled (ApplyHandoverUseCase): those run through their own use cases,
// each with its own transaction, and both are safe to repeat.
type ConfirmHandoverUseCase struct {
	db     *gorm.DB
	reader shippingDomain.HandoverPackageReader
	repo   shippingDomain.HandoverRepository
	outbox eventrecord.Enqueuer
}

func NewConfirmHandoverUseCase(db *gorm.DB, reader shippingDomain.HandoverPackageReader, repo shippingDomain.HandoverRepository, outbox eventrecord.Enqueuer) *ConfirmHandoverUseCase {
	return &ConfirmHandoverUseCase{db: db, reader: reader, repo: repo, outbox: outbox}
}

func (uc *ConfirmHandoverUseCase) Execute(ctx context.Context, in ConfirmHandoverInput) (*shippingDomain.Handover, error) {
	handler, err := shippingDomain.ParseHandoverHandler(in.Handler)
	if err != nil {
		return nil, err
	}
	if len(in.ShipmentIDs) == 0 {
		return nil, shippingDomain.ErrHandoverEmpty
	}
	var handover *shippingDomain.Handover
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		pkgs, err := uc.reader.FindByShipmentIDs(ctx, in.ShipmentIDs)
		if err != nil {
			return err
		}
		if missing := missingShipment(in.ShipmentIDs, pkgs); missing != "" {
			return fmt.Errorf("shipment %s: %w", missing, shippingDomain.ErrHandoverPackageNotFound)
		}
		h, err := shippingDomain.NewHandover(handler, pkgs, in.UserID)
		if err != nil {
			return err
		}
		if err := uc.repo.Create(ctx, h); err != nil {
			return err
		}
		handover = h
		return eventrecord.Record(ctx, uc.outbox, events.HandoverConfirmed, h.ID, eventrecord.Data{
			"handler": handler.String(), "courier_id": handler.CourierID, "carrier": string(handler.Carrier),
			"sales_order_ids": h.SalesOrderIDs(), "shipment_ids": shipmentIDs(h),
		})
	})
	if err != nil {
		return nil, fmt.Errorf("confirmHandover: %w", err)
	}
	return handover, nil
}

func missingShipment(ids []string, found []shippingDomain.HandoverPackage) string {
	have := make(map[string]bool, len(found))
	for _, p := range found {
		have[p.ShipmentID] = true
	}
	for _, id := range ids {
		if !have[id] {
			return id
		}
	}
	return ""
}

func shipmentIDs(h *shippingDomain.Handover) []string {
	out := make([]string, len(h.Items))
	for i, it := range h.Items {
		out[i] = it.ShipmentID
	}
	return out
}
