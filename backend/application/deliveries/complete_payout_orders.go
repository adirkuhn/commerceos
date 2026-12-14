package deliveries

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// PayoutOrderCompleter marks a delivered order Completed; repeating it is
// harmless.
type PayoutOrderCompleter interface {
	Complete(ctx context.Context, salesOrderID string) error
}

// CompletePayoutOrdersUseCase marks the orders of a new courier payment
// Completed: they were delivered and their delivery is being paid. It runs
// from the deliveries.payout.created event and is safe to run again after
// a partial failure. A payment voided before it ran completes nothing.
type CompletePayoutOrdersUseCase struct {
	db        *gorm.DB
	payouts   deliveriesDomain.PayoutRepository
	completer PayoutOrderCompleter
}

func NewCompletePayoutOrdersUseCase(db *gorm.DB, payouts deliveriesDomain.PayoutRepository, completer PayoutOrderCompleter) *CompletePayoutOrdersUseCase {
	return &CompletePayoutOrdersUseCase{db: db, payouts: payouts, completer: completer}
}

//events:delegated oms UpdateSalesOrderUseCase records the status change of each order
func (uc *CompletePayoutOrdersUseCase) Execute(ctx context.Context, payoutID string) error {
	var p *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		p, err = uc.payouts.Get(ctx, payoutID)
		return err
	})
	if err != nil {
		return fmt.Errorf("completePayoutOrders: %w", err)
	}
	if p.Status == deliveriesDomain.PayoutVoided {
		return nil
	}
	for _, id := range p.SalesOrderIDs() {
		if err := uc.completer.Complete(ctx, id); err != nil {
			return fmt.Errorf("completePayoutOrders: order %s: %w", id, err)
		}
	}
	return nil
}

// salesOrderStatusUpdater is application/oms.UpdateSalesOrderUseCase: the
// one path a status change takes (stock, channel push, notifications).
type salesOrderStatusUpdater interface {
	Execute(ctx context.Context, id string, in appoms.UpdateSalesOrderInput) (*omsDomain.SalesOrder, error)
}

// completable are the statuses a delivered order moves on to Completed
// from; any other (already completed, cancelled, refunded, failed, not
// paid yet) is left as it is.
var completable = map[omsDomain.SalesOrderStatus]bool{
	omsDomain.SalesOrderStatusPending:    true,
	omsDomain.SalesOrderStatusProcessing: true,
	omsDomain.SalesOrderStatusOnHold:     true,
	omsDomain.SalesOrderStatusShipped:    true,
}

// OrderCompleter completes an order through the sales-order use cases.
type OrderCompleter struct {
	orders  orderReader
	updater salesOrderStatusUpdater
	now     func() time.Time
}

func NewOrderCompleter(orders orderReader, updater salesOrderStatusUpdater, now func() time.Time) *OrderCompleter {
	return &OrderCompleter{orders: orders, updater: updater, now: now}
}

func (c *OrderCompleter) Complete(ctx context.Context, salesOrderID string) error {
	got, err := c.orders.Execute(ctx, salesOrderID)
	if errors.Is(err, omsDomain.ErrSalesOrderNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("completeOrder: %w", err)
	}
	if !completable[got.SalesOrder.Status] {
		return nil
	}
	status := omsDomain.SalesOrderStatusCompleted
	now := c.now()
	if _, err := c.updater.Execute(ctx, salesOrderID, appoms.UpdateSalesOrderInput{Status: &status, DateCompleted: &now}); err != nil {
		return fmt.Errorf("completeOrder: %w", err)
	}
	return nil
}
