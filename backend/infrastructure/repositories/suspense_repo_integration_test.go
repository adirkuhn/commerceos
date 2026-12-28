//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/suspense"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type suspenseShop struct {
	*payoutShop
	repo                   *repositories.SuspenseRepo
	invoiceID, documentID  string
	waitingIn, waitingOut  string
	customerID, supplierID string
}

// A shop with an invoice and a bill, each with a payment that waits for
// its bank transaction, one booked on an account, and bank rows.
func newSuspenseShop(t *testing.T) *suspenseShop {
	t.Helper()
	s := &suspenseShop{payoutShop: newPayoutShop(t), repo: nil}
	s.repo = repositories.NewSuspenseRepo(s.db)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		raw(`INSERT INTO customers (tenant_id, customer_type, company_name, email) VALUES (?, 'company', 'Buyer B.V.', 'b@example.com') RETURNING id`, &s.customerID, s.tid)
		raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Beans Ltd') RETURNING id`, &s.supplierID, s.tid)
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, customer_id, issue_date, due_date)
			VALUES (?, 'issued', '2026-0007', 'EUR', 'en', 'Buyer B.V.', ?, '2026-11-02', '2026-11-16') RETURNING id`, &s.invoiceID, s.tid, s.customerID)
		raw(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor, note) VALUES (?, ?, '2026-11-05', 12100, 'cash at the door') RETURNING id`,
			&s.waitingIn, s.tid, s.invoiceID)
		// Booked elsewhere: not waiting.
		exec(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor, ledger_account_id) VALUES (?, ?, '2026-11-06', 100, ?)`,
			s.tid, s.invoiceID, s.feesLedger)
		// Before the books start (the test passes Since 2026-01-01).
		exec(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor) VALUES (?, ?, '2025-12-30', 50)`, s.tid, s.invoiceID)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, currency, document_date)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'B-42', 'EUR', '2026-11-01') RETURNING id`, &s.documentID, s.tid, s.supplierID)
		raw(`INSERT INTO incoming_document_payments (tenant_id, document_id, paid_on, amount_minor) VALUES (?, ?, '2026-11-08', 4000) RETURNING id`,
			&s.waitingOut, s.tid, s.documentID)
		return nil
	}))
	return s
}

func since2026() *time.Time { d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); return &d }

func TestSuspenseRepo_Integration_WaitingPayments(t *testing.T) {
	t.Parallel()
	s := newSuspenseShop(t)

	var all, in, found []suspense.Payment
	var total int
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var err error
		if all, total, err = s.repo.WaitingPayments(ctx, suspense.Filter{Since: since2026(), Page: 1, PerPage: 10}); err != nil {
			return err
		}
		if in, _, err = s.repo.WaitingPayments(ctx, suspense.Filter{Direction: "in", Page: 1, PerPage: 10}); err != nil {
			return err
		}
		found, _, err = s.repo.WaitingPayments(ctx, suspense.Filter{Text: "beans", Page: 1, PerPage: 10})
		return err
	}))

	assert.Equal(t, 2, total, "not the one booked elsewhere, not the one before the books start")
	require.Len(t, all, 2)
	assert.Equal(t, suspense.Payment{Kind: suspense.IncomingPayment, ID: s.waitingOut, DocumentID: s.documentID, DocumentLabel: "B-42",
		PartyID: &s.supplierID, PartyName: "Beans Ltd", PaidOn: time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC), AmountMinor: 4000, Currency: "EUR"}, all[0], "newest first")
	assert.Equal(t, suspense.Payment{Kind: suspense.InvoicePayment, ID: s.waitingIn, DocumentID: s.invoiceID, DocumentLabel: "2026-0007",
		PartyID: &s.customerID, PartyName: "Buyer B.V.", PaidOn: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), AmountMinor: 12100, Currency: "EUR",
		Note: "cash at the door"}, all[1])

	assert.Len(t, in, 2, "money in: the invoice payment and the one before the books start (no Since)")
	for _, p := range in {
		assert.Equal(t, suspense.InvoicePayment, p.Kind)
	}
	require.Len(t, found, 1)
	assert.Equal(t, s.waitingOut, found[0].ID)
}

func TestSuspenseRepo_Integration_WaitingPayment(t *testing.T) {
	t.Parallel()
	s := newSuspenseShop(t)

	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		p, err := s.repo.WaitingPayment(ctx, suspense.IncomingPayment, s.waitingOut)
		require.NoError(t, err)
		assert.Equal(t, s.documentID, p.DocumentID)
		_, err = s.repo.WaitingPayment(ctx, suspense.InvoicePayment, s.waitingOut)
		assert.ErrorIs(t, err, suspense.ErrPaymentNotFound, "the kind names the table")
		return nil
	}))
}

func TestSuspenseRepo_Integration_Totals(t *testing.T) {
	t.Parallel()
	s := newSuspenseShop(t)
	matched := s.bankRow(t, "2026-11-10", 12100)
	s.bankRow(t, "2026-11-11", 500)
	s.bankRow(t, "2026-11-12", -200)
	s.bankRow(t, "2025-12-31", 999)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE invoice_payments SET bank_transaction_id = ?, bank_link = 'manual' WHERE id = ?`, matched, s.waitingIn).Error
	}))

	var pay, bank, bankAll suspense.Totals
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var err error
		if pay, err = s.repo.PaymentTotals(ctx, since2026()); err != nil {
			return err
		}
		if bank, err = s.repo.BankTotals(ctx, since2026()); err != nil {
			return err
		}
		bankAll, err = s.repo.BankTotals(ctx, nil)
		return err
	}))

	assert.Equal(t, suspense.Totals{Count: 1, MoneyInMinor: -4000}, pay, "the bill's payment out; the invoice's is matched now")
	assert.Equal(t, suspense.Totals{Count: 2, MoneyInMinor: 300}, bank, "500 in and 200 out open; the matched one left out")
	assert.Equal(t, suspense.Totals{Count: 3, MoneyInMinor: 1299}, bankAll)
}
