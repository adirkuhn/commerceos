package invoices

import (
	"context"
	"errors"
	"fmt"

	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Invoicing past paid orders in bulk (#326): for each order, the draft
// from the order (FromOrder), issued with its checkout payment recorded on
// the payment method's account (IssueSettled) -- the same steps as by
// hand, and never an email. An order is only invoiced when its payment can
// be recorded; what stops one is told per order.

// WithPastOrders lets the service list the orders to invoice.
func (s *Service) WithPastOrders(l invoices.PastOrderLister) *Service {
	s.pastOrders = l
	return s
}

// PastOrderCheck is one order as the preview sees it: ready, or Err says
// why not (invoices.ErrOrderInFiledPeriod is ready once the shop says so).
type PastOrderCheck struct {
	invoices.PastOrder
	Err error
}

// PastOrdersPreview is what a run would do.
type PastOrdersPreview struct {
	Orders []PastOrderCheck
	// More: the filter takes more orders than one run does.
	More bool
}

// PastOrderOutcome is one order's run: its invoice, or why none.
type PastOrderOutcome struct {
	SalesOrderID string
	InvoiceID    string
	Err          error
}

// PreviewPastOrders checks each order the filter takes, writing nothing.
func (s *Service) PreviewPastOrders(ctx context.Context, f invoices.PastOrderFilter) (PastOrdersPreview, error) {
	if err := f.Validate(); err != nil {
		return PastOrdersPreview{}, fmt.Errorf("previewPastOrders: %w", err)
	}
	if s.pastOrders == nil {
		return PastOrdersPreview{}, errors.New("previewPastOrders: no order lister")
	}
	var orders []invoices.PastOrder
	var out PastOrdersPreview
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		orders, out.More, err = s.pastOrders.ListUninvoiced(ctx, f, invoices.MaxPastOrders)
		return err
	})
	if err != nil {
		return PastOrdersPreview{}, fmt.Errorf("previewPastOrders: %w", err)
	}
	for _, o := range orders {
		_, err := s.tryPastOrder(ctx, o.SalesOrderID, false, false)
		if ctx.Err() != nil {
			return PastOrdersPreview{}, fmt.Errorf("previewPastOrders: %w", ctx.Err())
		}
		out.Orders = append(out.Orders, PastOrderCheck{PastOrder: o, Err: err})
	}
	return out, nil
}

// InvoicePastOrders invoices each order on its own: one that cannot be
// done is told and the rest go on. An order invoiced already is never
// invoiced again. includeFiled invoices orders dated in a filed VAT period
// or closed year too.
func (s *Service) InvoicePastOrders(ctx context.Context, orderIDs []string, includeFiled bool) ([]PastOrderOutcome, error) {
	switch {
	case len(orderIDs) == 0:
		return nil, fmt.Errorf("invoicePastOrders: %w", invoices.ErrBulkEmpty)
	case len(orderIDs) > invoices.MaxPastOrders:
		return nil, fmt.Errorf("invoicePastOrders: %w", invoices.ErrBulkTooMany)
	}
	out := make([]PastOrderOutcome, 0, len(orderIDs))
	for _, id := range orderIDs {
		o := PastOrderOutcome{SalesOrderID: id}
		inv, err := s.tryPastOrder(ctx, id, true, includeFiled)
		if err == nil {
			o.InvoiceID = inv.ID
			if _, unsettled, issueErr := s.IssueSettled(ctx, inv.ID); issueErr != nil {
				err = issueErr
			} else if unsettled != nil {
				// Checked ready a moment ago: the invoice stands, open.
				err = unsettled
			}
		}
		if ctx.Err() != nil {
			return out, fmt.Errorf("invoicePastOrders: %w", ctx.Err())
		}
		o.Err = err
		out = append(out, o)
	}
	return out, nil
}

// tryPastOrder builds the order's draft and checks its payment can be
// recorded, in one transaction; the draft is stored only when keep and it
// can. The error is the order's own (ErrOrderAlreadyInvoiced, a payment
// state's, ErrOrderInFiledPeriod) or a failure.
func (s *Service) tryPastOrder(ctx context.Context, orderID string, keep, includeFiled bool) (*invoices.Invoice, error) {
	var out invoices.Invoice
	var why error
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.buildFromOrder(ctx, orderID, OrderTerms{})
		if err != nil {
			return err
		}
		plan, err := s.orderPayment(ctx, inv)
		if err != nil {
			return err
		}
		if plan.State != OrderPaymentReady {
			why = plan.why()
			return nil
		}
		if !includeFiled {
			filed, err := s.orderInLockedPeriod(ctx, orderID)
			if err != nil {
				return err
			}
			if filed {
				why = invoices.ErrOrderInFiledPeriod
				return nil
			}
		}
		if !keep {
			return nil
		}
		out = inv
		return s.saveOrderDraft(ctx, &out)
	})
	switch {
	case err != nil:
		return nil, err
	case why != nil:
		return nil, why
	case !keep:
		return nil, nil
	}
	return &out, nil
}

// orderInLockedPeriod: the order's day is in a filed VAT period or a
// closed year.
func (s *Service) orderInLockedPeriod(ctx context.Context, orderID string) (bool, error) {
	if s.orderPayments == nil || s.orderPayments.Locks == nil {
		return false, nil
	}
	order, err := s.orders.FindByID(ctx, orderID)
	if err != nil {
		return false, err
	}
	day, err := shopday.Today(ctx, s.shop, order.OccurredAt)
	if err != nil {
		return false, err
	}
	lock, err := s.orderPayments.Locks.Lock(ctx)
	if err != nil {
		return false, err
	}
	return lock.Check(day, false) != nil, nil
}
