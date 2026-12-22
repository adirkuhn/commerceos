package invoices

import (
	"context"
	"errors"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
)

// The link between an order's payment and the invoice payment it was
// recorded as (#282): SettleFromOrder keeps the order's id on the payment
// it records (external_refs, source order -- OrderPayment.input), so no
// column repeats it. Removing the order's payment removes those invoice
// payments, and deleting one of them removes the order's payment.

// PaymentsFromOrderInTx is the order's invoice and the payments on it that
// were recorded from the order's payment, in the caller's transaction; a
// nil invoice when the order has none.
func (s *Service) PaymentsFromOrderInTx(ctx context.Context, salesOrderID string) (*invoices.Invoice, []invoices.Payment, error) {
	inv, err := s.repo.FindBySalesOrder(ctx, salesOrderID)
	if errors.Is(err, invoices.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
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
