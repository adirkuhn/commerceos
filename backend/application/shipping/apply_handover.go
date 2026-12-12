package shipping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// HandoverCourierAssigner gives orders to a courier of the shop (the
// deliveries module's assignment use case, behind this port). Repeating it
// must be harmless.
type HandoverCourierAssigner interface {
	AssignToCourier(ctx context.Context, salesOrderIDs []string, courierID string) error
}

// HandoverOrderShipper marks an order Shipped the way every other shipped
// signal does (channel push, customer notification …), leaving an order
// already past Processing as it is.
type HandoverOrderShipper interface {
	MarkShipped(ctx context.Context, salesOrderID string) error
}

// ApplyHandoverUseCase carries a confirmed handover out: a courier's
// handover first assigns the orders to the courier, then every order is
// marked Shipped. It runs from the shipping.handover.confirmed event and
// is safe to run again after a partial failure.
type ApplyHandoverUseCase struct {
	db       *gorm.DB
	repo     shippingDomain.HandoverRepository
	assigner HandoverCourierAssigner
	shipper  HandoverOrderShipper
}

func NewApplyHandoverUseCase(db *gorm.DB, repo shippingDomain.HandoverRepository, assigner HandoverCourierAssigner, shipper HandoverOrderShipper) *ApplyHandoverUseCase {
	return &ApplyHandoverUseCase{db: db, repo: repo, assigner: assigner, shipper: shipper}
}

//events:delegated deliveries AssignmentsUseCase (deliveries.assignment.assigned) and oms UpdateSalesOrderUseCase (the status change) record the events
func (uc *ApplyHandoverUseCase) Execute(ctx context.Context, handoverID string) error {
	var h *shippingDomain.Handover
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		h, err = uc.repo.Get(ctx, handoverID)
		return err
	})
	if err != nil {
		return fmt.Errorf("applyHandover: %w", err)
	}
	if h.Handler.IsCourier() {
		if err := uc.assigner.AssignToCourier(ctx, h.SalesOrderIDs(), h.Handler.CourierID); err != nil {
			return fmt.Errorf("applyHandover: assign courier: %w", err)
		}
	}
	for _, id := range h.SalesOrderIDs() {
		if err := uc.shipper.MarkShipped(ctx, id); err != nil {
			return fmt.Errorf("applyHandover: order %s: %w", id, err)
		}
	}
	return nil
}
