package oms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type salesOrderUpdater interface {
	Execute(ctx context.Context, id string, in UpdateSalesOrderInput) (*omsDomain.SalesOrder, error)
}

type activityLog interface {
	Create(ctx context.Context, a *omsDomain.SalesOrderActivity) error
	ListBySalesOrder(ctx context.Context, salesOrderID string) ([]omsDomain.SalesOrderActivity, error)
}

// SalesOrderPaymentUseCase marks an order that waits for its payment as
// paid -- by hand, or because its invoice was paid in full -- and takes
// that back when a payment on the invoice is deleted. Paid means a paid
// date and status processing (or the shipped or completed status a payment
// removal took away, see SalesOrder.StatusWhenPaid); the status change goes through
// UpdateSalesOrderUseCase, so a pending order takes its stock then and the
// channels and order rules hear of it like any status change. Each step is
// logged to the order's activity feed, which is also what says the
// invoice paid it (see omsDomain.LastPaidByInvoice).
type SalesOrderPaymentUseCase struct {
	db         *gorm.DB
	orderRepo  omsDomain.SalesOrderRepository
	update     salesOrderUpdater
	activities activityLog
	outbox     eventrecord.Enqueuer
	now        func() time.Time
}

func NewSalesOrderPaymentUseCase(db *gorm.DB, orderRepo omsDomain.SalesOrderRepository, update salesOrderUpdater, activities activityLog, outbox eventrecord.Enqueuer) *SalesOrderPaymentUseCase {
	return &SalesOrderPaymentUseCase{db: db, orderRepo: orderRepo, update: update, activities: activities, outbox: outbox, now: time.Now}
}

// MarkPaid is staff's "Mark as paid": the order must wait for its payment
// (omsDomain.SalesOrder.CanMarkPaid).
func (uc *SalesOrderPaymentUseCase) MarkPaid(ctx context.Context, salesOrderID, userID string) (*omsDomain.SalesOrder, error) {
	order, log, err := uc.load(ctx, salesOrderID)
	if err != nil {
		return nil, fmt.Errorf("markSalesOrderPaid: %w", err)
	}
	if err := order.CanMarkPaid(); err != nil {
		return nil, fmt.Errorf("markSalesOrderPaid: %w", err)
	}
	paid, err := uc.pay(ctx, salesOrderID, order.StatusWhenPaid(log), omsDomain.SalesOrderActivity{
		UserID: userID, ActivityType: omsDomain.ActivityTypeMarkedPaid, Summary: "Marked as paid",
		Metadata: omsDomain.PaymentActivityMetadata("", ""),
	})
	if err != nil {
		return nil, fmt.Errorf("markSalesOrderPaid: %w", err)
	}
	return paid, nil
}

// PaidByInvoice: the order's invoice was paid in full. An order that is
// not waiting for its payment (paid already, shipped, cancelled) is left
// as it is, so a redelivered event changes nothing.
func (uc *SalesOrderPaymentUseCase) PaidByInvoice(ctx context.Context, salesOrderID, invoiceID, invoiceNumber string) error {
	order, log, err := uc.load(ctx, salesOrderID)
	if err != nil {
		return fmt.Errorf("salesOrderPaidByInvoice: %w", err)
	}
	if err := order.CanMarkPaid(); err != nil {
		if errors.Is(err, omsDomain.ErrSalesOrderAlreadyPaid) || errors.Is(err, omsDomain.ErrSalesOrderNotPayable) {
			return nil
		}
		return fmt.Errorf("salesOrderPaidByInvoice: %w", err)
	}
	if _, err := uc.pay(ctx, salesOrderID, order.StatusWhenPaid(log), omsDomain.SalesOrderActivity{
		UserID: omsDomain.SystemUserID, ActivityType: omsDomain.ActivityTypePaidByInvoice, Summary: "Paid through invoice " + invoiceNumber,
		Metadata: omsDomain.PaymentActivityMetadata(invoiceID, invoiceNumber),
	}); err != nil {
		return fmt.Errorf("salesOrderPaidByInvoice: %w", err)
	}
	return nil
}

// UnpaidByInvoice: a payment on the order's invoice was deleted and the
// invoice is open again. Only an order that invoice paid, still processing
// and not yet packed or fulfilled, goes back to awaiting payment; anything
// else is left alone.
func (uc *SalesOrderPaymentUseCase) UnpaidByInvoice(ctx context.Context, salesOrderID, invoiceID, invoiceNumber string) error {
	var revert bool
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		order, err := uc.orderRepo.FindByID(ctx, salesOrderID)
		if err != nil {
			return err
		}
		if !order.CanRevertInvoicePayment() {
			return nil
		}
		log, err := uc.activities.ListBySalesOrder(ctx, salesOrderID)
		if err != nil {
			return err
		}
		revert = omsDomain.LastPaidByInvoice(log, invoiceID)
		return nil
	})
	if err != nil {
		return fmt.Errorf("salesOrderUnpaidByInvoice: %w", err)
	}
	if !revert {
		return nil
	}
	status := omsDomain.SalesOrderStatusAwaitingPayment
	if _, err := uc.update.Execute(ctx, salesOrderID, UpdateSalesOrderInput{Status: &status, ClearDatePaid: true}); err != nil {
		return fmt.Errorf("salesOrderUnpaidByInvoice: %w", err)
	}
	if err := uc.log(ctx, salesOrderID, omsDomain.SalesOrderActivity{
		UserID: omsDomain.SystemUserID, ActivityType: omsDomain.ActivityTypeUnpaidByInvoice, Summary: "Payment on invoice " + invoiceNumber + " removed: awaiting payment again",
		Metadata: omsDomain.PaymentActivityMetadata(invoiceID, invoiceNumber),
	}); err != nil {
		return fmt.Errorf("salesOrderUnpaidByInvoice: %w", err)
	}
	return nil
}

// load is the order and its activity log (newest first), which says the
// status being paid gives it (SalesOrder.StatusWhenPaid).
func (uc *SalesOrderPaymentUseCase) load(ctx context.Context, salesOrderID string) (*omsDomain.SalesOrder, []omsDomain.SalesOrderActivity, error) {
	var order *omsDomain.SalesOrder
	var log []omsDomain.SalesOrderActivity
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if order, err = uc.orderRepo.FindByID(ctx, salesOrderID); err != nil {
			return err
		}
		log, err = uc.activities.ListBySalesOrder(ctx, salesOrderID)
		return err
	})
	return order, log, err
}

// pay gives the order its paid date and status (processing, or the one a
// payment removal took away) and logs activity.
func (uc *SalesOrderPaymentUseCase) pay(ctx context.Context, salesOrderID string, status omsDomain.SalesOrderStatus, activity omsDomain.SalesOrderActivity) (*omsDomain.SalesOrder, error) {
	paidAt := uc.now()
	paid, err := uc.update.Execute(ctx, salesOrderID, UpdateSalesOrderInput{Status: &status, DatePaid: &paidAt})
	if err != nil {
		return nil, err
	}
	if err := uc.log(ctx, salesOrderID, activity); err != nil {
		return nil, err
	}
	return paid, nil
}

func (uc *SalesOrderPaymentUseCase) log(ctx context.Context, salesOrderID string, activity omsDomain.SalesOrderActivity) error {
	return tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		activity.TenantID = tenant.IDFromContext(ctx)
		activity.SalesOrderID = salesOrderID
		if err := uc.activities.Create(ctx, &activity); err != nil {
			return err
		}
		return recordActivity(ctx, uc.outbox, activity)
	})
}
