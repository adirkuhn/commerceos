//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An invoice issued with the paid text, paid by a bank row: unlinking the
// bank match deletes the payment through the invoices use case, so the
// invoice asks to be paid again -- as deleting the payment on the invoice
// page does -- with one payment-deleted event (#173).
func TestBankUnlink_Integration_AnInvoiceIssuedPaidAsksToBePaidAgain(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	texts := dochttp.NewService(s.db, s.outbox, nil, "")
	invSvc := invoicehandler.NewService(s.db, s.outbox)

	var invoiceID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0173', 'EUR', 'en', 'Example Buyer', '2026-11-02', '2026-11-16') RETURNING id`, &invoiceID, s.tid)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			VALUES (?, ?, 1, 'Coffee beans', 1000, 12100, 0)`, s.tid, invoiceID).Error)
		return nil
	}))
	inv, err := invSvc.Get(s.ctx, invoiceID)
	require.NoError(t, err)
	require.Equal(t, int64(12100), inv.Totals().Gross)
	paidText, err := texts.PaymentText(s.ctx, *inv, true)
	require.NoError(t, err)
	asksText, err := texts.PaymentText(s.ctx, *inv, false)
	require.NoError(t, err)
	require.NotEqual(t, paidText, asksText)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE invoices SET payment_text = ? WHERE id = ?`, paidText, invoiceID).Error
	}))
	inv, err = invSvc.Get(s.ctx, invoiceID)
	require.NoError(t, err)
	says, err := texts.SaysPaid(s.ctx, *inv)
	require.NoError(t, err)
	require.True(t, says, "issued with the paid text")

	rowID := s.bankRow(t, "2026-11-03", 12100)
	m, err := s.svc.Link(s.ctx, rowID, bankingapp.LinkInput{InvoiceID: invoiceID})
	require.NoError(t, err)
	require.Len(t, m.Payments, 1)
	before := len(s.outbox.Events)

	_, err = s.svc.Unlink(s.ctx, rowID, bankingapp.UnlinkInput{PaymentID: m.Payments[0].PaymentID})
	require.NoError(t, err)

	inv, err = invSvc.Get(s.ctx, invoiceID)
	require.NoError(t, err)
	assert.Empty(t, inv.Payments)
	assert.Equal(t, invoices.Issued, inv.Status)
	assert.Equal(t, asksText, inv.PaymentText, "asks to be paid again")
	var deleted, changed int
	for _, e := range s.outbox.Events[before:] {
		switch e.Subject {
		case events.InvoicePaymentDeleted.Subject:
			deleted++
			assert.Equal(t, rowID, e.Data()["bank_transaction_id"])
		case events.InvoicePaymentTextChanged.Subject:
			changed++
		}
	}
	assert.Equal(t, 1, deleted, "one payment-deleted event per unlink")
	assert.Equal(t, 1, changed)
}

// An invoice issued asking to be paid, then paid in full by a bank row
// matched later: it switches to the paid text in the match's transaction
// (#180), and back when the match is undone (#173/#145). A partial match
// changes nothing.
func TestBankMatch_Integration_SettlingInFullSaysPaid(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	texts := dochttp.NewService(s.db, s.outbox, nil, "")
	invSvc := invoicehandler.NewService(s.db, s.outbox)

	var invoiceID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0180', 'EUR', 'en', 'Example Buyer', '2026-11-02', '2026-11-16') RETURNING id`, &invoiceID, s.tid)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			VALUES (?, ?, 1, 'Coffee beans', 1000, 12100, 0)`, s.tid, invoiceID).Error)
		return nil
	}))
	inv, err := invSvc.Get(s.ctx, invoiceID)
	require.NoError(t, err)
	paidText, err := texts.PaymentText(s.ctx, *inv, true)
	require.NoError(t, err)
	asksText, err := texts.PaymentText(s.ctx, *inv, false)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE invoices SET payment_text = ? WHERE id = ?`, asksText, invoiceID).Error
	}))

	part := s.bankRow(t, "2026-11-03", 2100)
	_, err = s.svc.Link(s.ctx, part, bankingapp.LinkInput{InvoiceID: invoiceID})
	require.NoError(t, err)
	inv, err = invSvc.Get(s.ctx, invoiceID)
	require.NoError(t, err)
	assert.Equal(t, asksText, inv.PaymentText, "paid in part: still asks")

	rest := s.bankRow(t, "2026-11-04", 10000)
	before := len(s.outbox.Events)
	m, err := s.svc.Link(s.ctx, rest, bankingapp.LinkInput{InvoiceID: invoiceID})
	require.NoError(t, err)
	inv, err = invSvc.Get(s.ctx, invoiceID)
	require.NoError(t, err)
	assert.Equal(t, paidText, inv.PaymentText, "settled in full: says paid")
	changed := 0
	for _, e := range s.outbox.Events[before:] {
		if e.Subject == events.InvoicePaymentTextChanged.Subject {
			changed++
			assert.Equal(t, map[string][2]any{"says_paid": {false, true}}, e.Changes())
		}
	}
	assert.Equal(t, 1, changed)

	_, err = s.svc.Unlink(s.ctx, rest, bankingapp.UnlinkInput{PaymentID: m.Payments[0].PaymentID})
	require.NoError(t, err)
	inv, err = invSvc.Get(s.ctx, invoiceID)
	require.NoError(t, err)
	assert.Equal(t, asksText, inv.PaymentText, "unlinked: asks again")
}
