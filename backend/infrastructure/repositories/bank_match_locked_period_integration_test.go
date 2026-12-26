//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// lockedBooks is what a match must leave alone in a locked period: every
// line of every entry dated on or before the lock.
func (s *payoutShop) lockedBooks(t *testing.T, to string) []string {
	t.Helper()
	var out []string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT e.id::text || ' ' || e.entry_date::text || ' ' || l.ledger_account_id::text || ' ' || l.amount_minor::text
			FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id WHERE e.entry_date <= ? ORDER BY 1`, to).Scan(&out).Error
	}))
	require.NotEmpty(t, out)
	return out
}

// entryDates are the dates of the entries posted for source id (a bank
// row: its payments post with it), and of their reversals.
func (s *payoutShop) entryDates(t *testing.T, id string) []string {
	t.Helper()
	var out []string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT entry_date::text FROM journal_entries
			WHERE source_id = ? OR reverses_entry_id IN (SELECT id FROM journal_entries WHERE source_id = ?) ORDER BY created_at, entry_date`,
			id, id).Scan(&out).Error
	}))
	return out
}

func (s *payoutShop) role(t *testing.T, r ledger.Role) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT id FROM ledger_accounts WHERE role = ?`, string(r)).Scan(&id).Error
	}))
	require.NotEmpty(t, id, r)
	return id
}

func (s *payoutShop) synced(t *testing.T) {
	t.Helper()
	problems, err := s.post.SyncAll(s.ctx, false)
	require.NoError(t, err)
	require.Zero(t, problems, "everything posts")
}

// #303: a sales invoice of 20 August, paid by bank on 26 August, matched
// after Q3's VAT return is filed. The match is allowed: the invoice is paid
// on 26 August, the payment's entry lands on 1 October (the first open
// day), suspense and debtors clear, nothing dated in Q3 changes and the
// filed return and its corrections stay as they are. Undoing it restores
// the balances, again on 1 October.
func TestBankMatch_Integration_InAFiledVATPeriod(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	debtors := s.role(t, ledger.RoleDebtors)
	var invoiceID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var codeID string
		raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
			VALUES (?, 'sales_high', 'High', 'sales', 2100, '["1a"]'::jsonb, TRUE, 0) RETURNING id`, &codeID, s.tid)
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0303', 'EUR', 'en', 'Example Buyer', '2026-08-20', '2026-09-03') RETURNING id`, &invoiceID, s.tid)
		return tx(ctx).Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor,
			vat_code_id, vat_rate_basis_points) VALUES (?, ?, 1, 'Coffee beans', 1000, 10000, ?, 2100)`, s.tid, invoiceID, codeID).Error
	}))
	rowID := s.bankRow(t, "2026-08-26", 12100)
	s.synced(t)
	require.Equal(t, int64(12100), ledgerBalance(t, s.ctx, s.db, debtors), "the invoice is open")
	require.Equal(t, int64(-12100), ledgerBalance(t, s.ctx, s.db, s.suspenseLA), "the bank row waits on suspense")

	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes)
			VALUES (?, '2026-07-01', '2026-09-30', 'quarter', NOW(), '{}')`, s.tid).Error
	}))
	vat := repositories.NewVATReturnRepo(s.db)
	type figures struct {
		rows, corrections []vatreturn.Row
		changed           []string
	}
	vatFigures := func() (f figures) {
		require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
			ps, err := vat.Periods(ctx)
			require.NoError(t, err)
			var q3 *vatreturn.Period
			for i := range ps {
				if ps[i].Start.Format(time.DateOnly) == "2026-07-01" {
					q3 = &ps[i]
				}
			}
			require.NotNil(t, q3)
			if f.rows, err = vat.Rows(ctx, q3.Start, q3.End); err != nil {
				return err
			}
			f.corrections, f.changed, err = vat.CorrectionRows(ctx, *q3)
			return err
		}))
		return f
	}
	vatBefore := vatFigures()
	require.NotEmpty(t, vatBefore.rows, "the invoice's VAT is on the filed return")
	locked := s.lockedBooks(t, "2026-09-30")

	m, err := s.svc.Link(s.ctx, rowID, bankingapp.LinkInput{InvoiceID: invoiceID})

	require.NoError(t, err)
	require.Len(t, m.Payments, 1)
	require.NotNil(t, m.BookedOn)
	assert.Equal(t, "2026-10-01", m.BookedOn.Format(time.DateOnly))
	var paidOn string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT paid_on::text FROM invoice_payments WHERE id = ?`, m.Payments[0].PaymentID).Scan(&paidOn).Error
	}))
	assert.Equal(t, "2026-08-26", paidOn, "paid on the bank's date")
	s.synced(t)
	assert.Equal(t, []string{"2026-08-26", "2026-10-01", "2026-10-01"}, s.entryDates(t, rowID),
		"the row's entry in Q3 stays; the change is reversed and posted again on the first open day")
	assert.Zero(t, ledgerBalance(t, s.ctx, s.db, s.suspenseLA), "suspense cleared")
	assert.Zero(t, ledgerBalance(t, s.ctx, s.db, debtors), "debtors equal the open invoices: none")
	assert.Equal(t, locked, s.lockedBooks(t, "2026-09-30"), "nothing dated in the filed period added, changed or removed")
	assert.Equal(t, vatBefore, vatFigures(), "the filed return and its corrections stay")

	_, err = s.svc.Unlink(s.ctx, rowID, bankingapp.UnlinkInput{PaymentID: m.Payments[0].PaymentID})

	require.NoError(t, err)
	s.synced(t)
	assert.Equal(t, int64(-12100), ledgerBalance(t, s.ctx, s.db, s.suspenseLA), "back on suspense")
	assert.Equal(t, int64(12100), ledgerBalance(t, s.ctx, s.db, debtors), "the invoice is open again")
	assert.Equal(t, []string{"2026-08-26", "2026-10-01", "2026-10-01", "2026-10-01", "2026-10-01"}, s.entryDates(t, rowID),
		"undone on the first open day too")
	assert.Equal(t, locked, s.lockedBooks(t, "2026-09-30"))
	assert.Equal(t, vatBefore, vatFigures())
}

// The same for a closed financial year: a supplier's bill of December,
// paid in December, matched once the year is closed, is booked on 1
// January; undoing it restores creditors.
func TestBankMatch_Integration_InAClosedYear(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	creditors := s.role(t, ledger.RoleCreditors)
	var docID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var supplierID string
		raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Example Supplies BV') RETURNING id`, &supplierID, s.tid)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-303', '2025-12-10', 'EUR') RETURNING id`, &docID, s.tid, supplierID)
		var costs string
		raw(`SELECT id FROM ledger_accounts WHERE type = 'expenses' ORDER BY code LIMIT 1`, &costs)
		return tx(ctx).Exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, description, quantity_milli, unit_price_minor,
			vat_rate_basis_points, ledger_account_id) VALUES (?, ?, 1, 'Packaging', 1000, 6050, 0, ?)`, s.tid, docID, costs).Error
	}))
	rowID := s.bankRow(t, "2025-12-20", -6050)
	s.synced(t)
	require.Equal(t, int64(-6050), ledgerBalance(t, s.ctx, s.db, creditors), "the bill is open")
	require.Equal(t, int64(6050), ledgerBalance(t, s.ctx, s.db, s.suspenseLA), "the bank row waits on suspense")
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO financial_years (tenant_id, start_date, end_date, closed_at) VALUES (?, '2025-01-01', '2025-12-31', NOW())`, s.tid).Error
	}))
	locked := s.lockedBooks(t, "2025-12-31")

	m, err := s.svc.Link(s.ctx, rowID, bankingapp.LinkInput{IncomingID: docID})

	require.NoError(t, err)
	require.Len(t, m.Payments, 1)
	require.NotNil(t, m.BookedOn)
	assert.Equal(t, "2026-01-01", m.BookedOn.Format(time.DateOnly))
	s.synced(t)
	assert.Equal(t, []string{"2025-12-20", "2026-01-01", "2026-01-01"}, s.entryDates(t, rowID))
	assert.Zero(t, ledgerBalance(t, s.ctx, s.db, s.suspenseLA), "suspense cleared")
	assert.Zero(t, ledgerBalance(t, s.ctx, s.db, creditors), "creditors equal the open bills: none")
	assert.Equal(t, locked, s.lockedBooks(t, "2025-12-31"), "nothing in the closed year changes")

	_, err = s.svc.Unlink(s.ctx, rowID, bankingapp.UnlinkInput{PaymentID: m.Payments[0].PaymentID})

	require.NoError(t, err)
	s.synced(t)
	assert.Equal(t, int64(-6050), ledgerBalance(t, s.ctx, s.db, creditors))
	assert.Equal(t, int64(6050), ledgerBalance(t, s.ctx, s.db, s.suspenseLA))
	assert.Equal(t, locked, s.lockedBooks(t, "2025-12-31"))
}
