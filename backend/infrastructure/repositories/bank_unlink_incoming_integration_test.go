//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A supplier's bill paid by a bank row, then unlinked: banking records and
// deletes the payment through the incoming use case (#210, as #173 for
// sales invoices), with one payment event each way and the payloads the
// events document.
func TestBankLink_Integration_IncomingPaymentGoesThroughTheUseCase(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	docs := repositories.NewIncomingDocumentRepo(s.db)

	var docID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var supplierID string
		raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Beispiel GmbH') RETURNING id`, &supplierID, s.tid)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-210', '2026-11-02', 'EUR') RETURNING id`, &docID, s.tid, supplierID)
		return tx(ctx).Exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			VALUES (?, ?, 1, 'Coffee beans', 1000, 6050, 0)`, s.tid, docID).Error
	}))

	rowID := s.bankRow(t, "2026-11-03", -6050)
	before := len(s.outbox.Events)
	m, err := s.svc.Link(s.ctx, rowID, bankingapp.LinkInput{IncomingID: docID})
	require.NoError(t, err)
	require.Len(t, m.Payments, 1)
	paymentID := m.Payments[0].PaymentID

	recorded := only(t, s.outbox.Events[before:], events.IncomingPaymentRecorded.Subject)
	assert.Equal(t, paymentID, recorded.Payload["entity_id"])
	assert.Equal(t, map[string]any{"document_id": docID, "amount_minor_units": float64(6050), "currency": "EUR",
		"paid_on": "2026-11-03", "balance_minor_units": float64(0)}, recorded.Data())

	before = len(s.outbox.Events)
	_, err = s.svc.Unlink(s.ctx, rowID, bankingapp.UnlinkInput{PaymentID: paymentID})
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		d, err := docs.Get(ctx, docID)
		require.NoError(t, err)
		assert.Empty(t, d.Payments)
		return nil
	}))
	deleted := only(t, s.outbox.Events[before:], events.IncomingPaymentDeleted.Subject)
	assert.Equal(t, paymentID, deleted.Payload["entity_id"])
	assert.Equal(t, map[string]any{"document_id": docID, "amount_minor_units": float64(6050), "bank_transaction_id": rowID}, deleted.Data())
}

// only is the one event of subject among evs.
func only(t *testing.T, evs []eventrecordtest.Event, subject string) eventrecordtest.Event {
	t.Helper()
	var out []eventrecordtest.Event
	for _, e := range evs {
		if e.Subject == subject {
			out = append(out, e)
		}
	}
	require.Len(t, out, 1, "one %s", subject)
	return out[0]
}
