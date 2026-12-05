package documents

import (
	"context"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// SendInvoiceByItself emails an issued invoice to its billing address
// with its workflow's email -- a recurring invoice set to send by itself,
// or an order rule's. It goes once per invoice however often asked: a
// run that repeats (a retried event, a second scheduler) gets the first
// send back.
func (s *Service) SendInvoiceByItself(ctx context.Context, id string) error {
	email, err := s.InvoiceEmail(ctx, id)
	if err != nil {
		return fmt.Errorf("sendInvoiceByItself: %w", err)
	}
	if len(email.To) == 0 {
		return fmt.Errorf("sendInvoiceByItself: %w", ErrInvalidRecipient)
	}
	_, err = s.SendIssued(ctx, id, invoices.SendRequest{Method: invoices.SendEmail, Recipients: email.To,
		Subject: strings.TrimSpace(email.Subject), Body: email.Body, IdempotencyKey: AutoSendKey(id)})
	if err != nil {
		return fmt.Errorf("sendInvoiceByItself: %w", err)
	}
	return nil
}

// AutoSendKey is the idempotency key of an invoice sending itself.
func AutoSendKey(invoiceID string) string { return "auto-send:" + invoiceID }
