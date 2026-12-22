package invoices

import (
	"context"
	"errors"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
)

// The link between an order's payment and the invoice payment it was
// recorded as (#282): SettleFromOrder keeps the order's id on the payment
// it records (external_refs, source order -- OrderPayment.input), so no
// column repeats it. Removing the order's payment removes those invoice
// payments, and deleting one of them removes the order's payment.

// Lock order (#282): a transaction that changes both an order's payment
// and its invoice -- removing the order's payment from either side,
// settling the invoice from the order, issuing it settled -- locks the
// order's row first, then the invoice's, so two such transactions queue
// instead of deadlocking, and the second sees what the first committed.

// lockOrderAndInvoice locks the order's row, then the invoice's (when
// invoiceID is not empty), and returns both as they are now.
func (s *Service) lockOrderAndInvoice(ctx context.Context, salesOrderID, invoiceID string) (*oms.SalesOrder, *invoices.Invoice, error) {
	order, err := s.orders.GetForUpdate(ctx, salesOrderID)
	if err != nil {
		return nil, nil, err
	}
	if invoiceID == "" {
		return order, nil, nil
	}
	inv, err := s.repo.GetForUpdate(ctx, invoiceID)
	if err != nil {
		return nil, nil, err
	}
	return order, inv, nil
}

// lockForOrderPayment locks inv's order and then inv, before the order's
// payment is recorded on it; an invoice without an order (or whose order
// is gone) has only its own row locked. It returns inv as it is now.
func (s *Service) lockForOrderPayment(ctx context.Context, inv invoices.Invoice) (*invoices.Invoice, error) {
	if inv.SalesOrderID == nil {
		return s.repo.GetForUpdate(ctx, inv.ID)
	}
	_, locked, err := s.lockOrderAndInvoice(ctx, *inv.SalesOrderID, inv.ID)
	if errors.Is(err, oms.ErrSalesOrderNotFound) {
		return s.repo.GetForUpdate(ctx, inv.ID)
	}
	return locked, err
}

// PaymentsFromOrderInTx locks the order's row and then its invoice's (see
// lockOrderAndInvoice), and is the order's invoice and the payments on it
// that were recorded from the order's payment, in the caller's
// transaction; a nil invoice when the order has none. A missing order is
// oms.ErrSalesOrderNotFound.
func (s *Service) PaymentsFromOrderInTx(ctx context.Context, salesOrderID string) (*invoices.Invoice, []invoices.Payment, error) {
	found, err := s.repo.FindBySalesOrder(ctx, salesOrderID)
	invoiceID := ""
	switch {
	case err == nil:
		invoiceID = found.ID
	case !errors.Is(err, invoices.ErrNotFound):
		return nil, nil, err
	}
	_, inv, err := s.lockOrderAndInvoice(ctx, salesOrderID, invoiceID)
	if err != nil || inv == nil {
		return nil, nil, err
	}
	if s.payRefs == nil || len(inv.Payments) == 0 {
		return inv, nil, nil
	}
	ids := make([]string, len(inv.Payments))
	for i, p := range inv.Payments {
		ids[i] = p.ID
	}
	refs, err := s.payRefs.RefsOf(ctx, paydedupe.InvoiceEntity, ids)
	if err != nil {
		return nil, nil, err
	}
	var out []invoices.Payment
	for _, p := range inv.Payments {
		if orderOf(refs[p.ID]) == salesOrderID {
			out = append(out, p)
		}
	}
	return inv, out, nil
}

// OrderOfPaymentInTx is the order whose payment the invoice payment was
// recorded from, "" for a payment from anywhere else, in the caller's
// transaction.
func (s *Service) OrderOfPaymentInTx(ctx context.Context, paymentID string) (string, error) {
	if s.payRefs == nil {
		return "", nil
	}
	refs, err := s.payRefs.RefsOf(ctx, paydedupe.InvoiceEntity, []string{paymentID})
	if err != nil {
		return "", err
	}
	return orderOf(refs[paymentID]), nil
}

// GetInTx is the invoice in the caller's transaction.
func (s *Service) GetInTx(ctx context.Context, id string) (*invoices.Invoice, error) {
	return s.repo.Get(ctx, id)
}

func orderOf(refs []dedupe.Ref) string {
	for _, r := range refs {
		if r.Source == paydedupe.SourceOrder {
			return r.ExternalID
		}
	}
	return ""
}
