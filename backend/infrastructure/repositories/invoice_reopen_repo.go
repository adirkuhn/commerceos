package repositories

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// ReopenFacts counts, by index, the invoice's sends (in any state) and the
// credit notes (drafts too) that credit it: what deciding a reopen needs
// besides the invoice itself (invoices.CheckReopen).
func (r *InvoiceRepo) ReopenFacts(ctx context.Context, invoiceID string) (invoices.ReopenFacts, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return invoices.ReopenFacts{}, err
	}
	var row struct {
		Sends       int
		CreditNotes int
	}
	if err := tx.Raw(`SELECT
		(SELECT count(*) FROM invoice_sends WHERE invoice_id = @id) AS sends,
		(SELECT count(*) FROM invoices WHERE credits_invoice_id = @id) AS credit_notes`,
		map[string]any{"id": invoiceID}).Scan(&row).Error; err != nil {
		return invoices.ReopenFacts{}, fmt.Errorf("invoiceRepo.ReopenFacts: %w", err)
	}
	return invoices.ReopenFacts{Sends: row.Sends, CreditNotes: row.CreditNotes}, nil
}
