//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A payment recorded before its bank row came (typed in, imported) waits
// for it; matching the row books it through the document's use case
// (#224, as #173/#214 for adding and deleting one): one booked event
// each, with the payload the events document, and the row matched.
func TestBankMatch_Integration_WaitingPaymentsAreBookedThroughTheUseCase(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)

	var docID, docPayID, invID, invPayID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var supplierID string
		raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Beispiel GmbH') RETURNING id`, &supplierID, s.tid)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-224', '2026-11-02', 'EUR') RETURNING id`, &docID, s.tid, supplierID)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			VALUES (?, ?, 1, 'Coffee beans', 1000, 6050, 0)`, s.tid, docID).Error)
		raw(`INSERT INTO incoming_document_payments (tenant_id, document_id, paid_on, amount_minor) VALUES (?, ?, '2026-11-02', 6050) RETURNING id`,
			&docPayID, s.tid, docID)
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0224', 'EUR', 'en', 'Example Buyer', '2026-11-02', '2026-11-16') RETURNING id`, &invID, s.tid)
		raw(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor) VALUES (?, ?, '2026-11-03', 12100) RETURNING id`,
			&invPayID, s.tid, invID)
		return nil
	}))

	// By hand: the supplier's payment waiting for its row.
	out := s.bankRow(t, "2026-11-03", -6050)
	before := len(s.outbox.Events)
	m, err := s.svc.Link(s.ctx, out, bankingapp.LinkInput{IncomingID: docID, AmountMinor: 6050})
	require.NoError(t, err)
	require.Len(t, m.Payments, 1)
	assert.Equal(t, docPayID, m.Payments[0].PaymentID, "the waiting payment, not a second one")
	booked := only(t, s.outbox.Events[before:], events.IncomingPaymentBooked.Subject)
	assert.Equal(t, docPayID, booked.Payload["entity_id"])
	assert.Equal(t, map[string]any{"document_id": docID, "bank_transaction_id": out}, booked.Data())
	only(t, s.outbox.Events[before:], events.BankTransactionMatched.Subject)
	for _, e := range s.outbox.Events[before:] {
		assert.NotEqual(t, events.IncomingPaymentRecorded.Subject, e.Subject, "booked, not recorded twice")
	}

	// Automatically: the invoice's payment the import recorded.
	in := s.bankRow(t, "2026-11-03", 12100)
	before = len(s.outbox.Events)
	ok, err := s.svc.MatchRecorded(s.ctx, in, banking.TargetInvoice, invID, time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), 12100)
	require.NoError(t, err)
	require.True(t, ok)
	booked = only(t, s.outbox.Events[before:], events.InvoicePaymentBooked.Subject)
	assert.Equal(t, invPayID, booked.Payload["entity_id"])
	assert.Equal(t, map[string]any{"invoice_id": invID, "bank_transaction_id": in}, booked.Data())
	only(t, s.outbox.Events[before:], events.BankTransactionMatched.Subject)

	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var got struct{ Doc, Inv string }
		require.NoError(t, tx(ctx).Raw(`SELECT
			(SELECT bank_transaction_id FROM incoming_document_payments WHERE id = ?) AS doc,
			(SELECT bank_transaction_id FROM invoice_payments WHERE id = ?) AS inv`, docPayID, invPayID).Scan(&got).Error)
		assert.Equal(t, out, got.Doc)
		assert.Equal(t, in, got.Inv)
		return nil
	}))
}
