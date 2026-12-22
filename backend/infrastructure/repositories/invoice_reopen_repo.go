package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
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

// KeptNumbersBetween lists, in order, the numbers of the shop's invoices
// reopened from issued (drafts that keep their number) dated from from
// through to: what holds a VAT period or a year open (periods.
// ReopenedInvoices). Read by invoices_kept_number_idx.
func (r *InvoiceRepo) KeptNumbersBetween(ctx context.Context, from, to time.Time) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	if err := tx.Raw(`SELECT number FROM invoices
		WHERE tenant_id = ? AND status = 'draft' AND number <> '' AND issue_date BETWEEN ? AND ?
		ORDER BY number`, tenant.IDFromContext(ctx), from, to).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.KeptNumbersBetween: %w", err)
	}
	return out, nil
}
