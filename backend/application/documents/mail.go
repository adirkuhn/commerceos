package documents

import (
	"context"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// SendInvoiceByItself emails an issued invoice to its billing address
// with its workflow's email -- a recurring invoice set to send by itself.
func (s *Service) SendInvoiceByItself(ctx context.Context, id string) error {
	email, err := s.InvoiceEmail(ctx, id)
	if err != nil {
		return fmt.Errorf("sendInvoiceByItself: %w", err)
	}
	if len(email.To) == 0 {
		return fmt.Errorf("sendInvoiceByItself: %w", ErrInvalidRecipient)
	}
	_, err = s.SendIssued(ctx, id, invoices.SendRequest{Method: invoices.SendEmail, Recipients: email.To,
		Subject: strings.TrimSpace(email.Subject), Body: email.Body})
	if err != nil {
		return fmt.Errorf("sendInvoiceByItself: %w", err)
	}
	return nil
}
