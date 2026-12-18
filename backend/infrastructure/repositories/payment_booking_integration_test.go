//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A payment recorded before its bank transaction came is matched with it
// afterwards; one paid from another account is booked there.
func TestBookPayment_matchesLaterOrBooksOnTheAccountPaidFrom(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	bank := repositories.NewBankingRepo(gdb)
	invRepo := repositories.NewInvoiceRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC)
	var bothPaid invoices.Payment
	var bothTx string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var lease, invoiceID, docID, supplierID string
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '0700', 'Lease', 'long_term_liabilities') RETURNING id`, &lease, tid)
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0001', 'EUR', 'en', 'Jan Voorbeeld', ?, ?) RETURNING id`, &invoiceID, tid, day, day)
		raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Example Cars B.V.') RETURNING id`, &supplierID, tid)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'CAR-1', ?, 'EUR') RETURNING id`, &docID, tid, supplierID, day)
		main := bankAccount(t, ctx, bank, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		in := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day, AmountMinor: 12100, Source: banking.SourceManual}
		require.NoError(t, bank.CreateTransaction(ctx, in))

		p := invoices.Payment{InvoiceID: invoiceID, PaidOn: day, AmountMinor: 12100}
		require.NoError(t, invRepo.AddPayment(ctx, &p))
		p.BankTransactionID, p.BankLink = &in.ID, "auto"
		require.NoError(t, invRepo.BookPayment(ctx, p))
		got, err := bank.GetTransaction(ctx, in.ID)
		require.NoError(t, err)
		assert.Equal(t, banking.Matched, got.State(), "the payment counts for the transaction")

		dp := incoming.Payment{DocumentID: docID, PaidOn: day, AmountMinor: 1800000}
		require.NoError(t, docRepo.AddPayment(ctx, &dp))
		dp.LedgerAccountID = &lease
		require.NoError(t, docRepo.BookPayment(ctx, dp))
		doc, err := docRepo.Get(ctx, docID)
		require.NoError(t, err)
		require.NotNil(t, doc.Payments[0].LedgerAccountID)
		assert.Equal(t, lease, *doc.Payments[0].LedgerAccountID)

		paidFrom := invoices.Payment{InvoiceID: invoiceID, PaidOn: day, AmountMinor: 5, LedgerAccountID: &lease}
		require.NoError(t, invRepo.AddPayment(ctx, &paidFrom))
		inv, err := invRepo.Get(ctx, invoiceID)
		require.NoError(t, err)
		require.Len(t, inv.Payments, 2)
		assert.Equal(t, &lease, inv.Payments[1].LedgerAccountID)

		assert.ErrorIs(t, docRepo.BookPayment(ctx, incoming.Payment{ID: dp.ID, DocumentID: invoiceID}), incoming.ErrPaymentNotFound)
		bothPaid, bothTx = paidFrom, in.ID
		return nil
	}))

	// Never both: a bank transaction and an account paid from.
	bothPaid.BankTransactionID, bothPaid.BankLink = &bothTx, "auto"
	assert.Error(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error { return invRepo.BookPayment(ctx, bothPaid) }))
}
