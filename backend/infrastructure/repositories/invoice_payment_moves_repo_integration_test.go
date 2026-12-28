//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/paymentmoves"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #325 end to end: payments booked on the Stripe account move to Revolut;
// the balances follow through posting (reversed and posted again), a
// payout's payment stays, and running it again moves nothing.
func TestPaymentMoves_Integration(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	var revolutLA, revolutID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1106', 'Revolut', 'liquid_assets') RETURNING id`, &revolutLA, s.tid)
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, provider, currency, ledger_account_id)
			VALUES (?, 'Revolut', 'payment_provider', 'revolut', 'EUR', ?) RETURNING id`, &revolutID, s.tid, revolutLA)
		return nil
	}))
	p1 := s.paid(t, "2026-0001", "2026-11-02", 1210, "")
	p2 := s.paid(t, "2026-0002", "2026-11-03", 500, "")
	inPayout := s.paid(t, "2026-0003", "2026-11-04", 900, "")
	s.paid(t, "2026-0004", "2026-12-01", 700, "") // outside the range
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var payout string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO provider_payouts (tenant_id, account_id, external_id, paid_on) VALUES (?, ?, 'po_1', '2026-11-05') RETURNING id`,
			s.tid, s.stripeID).Scan(&payout).Error)
		return tx(ctx).Exec(`INSERT INTO provider_payout_lines (tenant_id, payout_id, external_id, kind, occurred_on, gross_minor, invoice_payment_id)
			VALUES (?, ?, 'txn_1', 'charge', '2026-11-04', 900, ?)`, s.tid, payout, inPayout).Error
	}))
	require.Equal(t, int64(1210+500+900+700), s.balance(t, s.stripeLA))

	svc := paymentmoves.NewService(s.db, s.repo, repositories.NewPaymentMovesRepo(), repositories.NewPeriodsRepo(s.db), s.outbox)
	november := invoices.PaymentMoveFilter{From: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}

	p, err := svc.Preview(s.ctx, s.stripeID, revolutID, november)
	require.NoError(t, err)
	require.Len(t, p.Payments, 3)
	assert.Equal(t, []string{p1, p2, inPayout}, []string{p.Payments[0].PaymentID, p.Payments[1].PaymentID, p.Payments[2].PaymentID})
	assert.Equal(t, "2026-0001", p.Payments[0].InvoiceNumber)
	assert.True(t, p.Payments[2].InPayout)
	assert.Equal(t, int64(1710), p.TotalMinor)
	assert.Equal(t, int64(3310), p.From.BalanceMinor)
	assert.Equal(t, int64(3310-1710), p.From.AfterMinor)
	assert.Equal(t, int64(1710), p.To.AfterMinor)

	f := november
	f.WithoutOrder = true
	f.Currency = "EUR"
	var narrowed []invoices.BookedPayment
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		f.NumberPrefix = "2026-0002"
		narrowed, _, err = repositories.NewPaymentMovesRepo().BookedOn(ctx, s.stripeLA, f, 10)
		return err
	}))
	require.Len(t, narrowed, 1)
	assert.Equal(t, p2, narrowed[0].PaymentID)

	out, err := svc.Move(s.ctx, s.stripeID, revolutID, []string{p1, p2, inPayout})
	require.NoError(t, err)
	assert.NoError(t, out[0].Err)
	assert.NoError(t, out[1].Err)
	assert.ErrorIs(t, out[2].Err, invoices.ErrPaymentInPayout)
	for _, id := range []string{p1, p2} {
		require.NoError(t, s.post.Sync(s.ctx, posting.InvoicePayment, id))
	}
	assert.Equal(t, int64(900+700), ledgerBalance(t, s.ctx, s.db, s.stripeLA))
	assert.Equal(t, int64(1710), ledgerBalance(t, s.ctx, s.db, revolutLA))

	again, err := svc.Move(s.ctx, s.stripeID, revolutID, []string{p1, p2})
	require.NoError(t, err)
	assert.ErrorIs(t, again[0].Err, invoices.ErrPaymentNotOnAccount)
	assert.ErrorIs(t, again[1].Err, invoices.ErrPaymentNotOnAccount)
	assert.Equal(t, int64(1710), s.balance(t, revolutLA), "run twice, nothing moves twice")
}

// As commerceos_app: another shop's payments are neither listed nor moved.
func TestPaymentMovesRepo_TenantIsolation(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	tidA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	var ledgerA, otherA, paymentA string
	require.NoError(t, tenant.WithTenant(ctxA, superDB, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1105', 'Stripe', 'liquid_assets') RETURNING id`, &ledgerA, tidA)
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1106', 'Revolut', 'liquid_assets') RETURNING id`, &otherA, tidA)
		var inv string
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0001', 'EUR', 'en', 'Example Buyer', '2026-11-02', '2026-11-02') RETURNING id`, &inv, tidA)
		raw(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor, ledger_account_id) VALUES (?, ?, '2026-11-02', 1210, ?) RETURNING id`,
			&paymentA, tidA, inv, ledgerA)
		return nil
	}))
	repo := repositories.NewPaymentMovesRepo()
	f := invoices.PaymentMoveFilter{From: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		got, _, err := repo.BookedOn(ctx, ledgerA, f, 10)
		require.NoError(t, err)
		assert.Empty(t, got)
		_, moved, err := repo.Move(ctx, paymentA, ledgerA, otherA)
		require.NoError(t, err)
		assert.False(t, moved)
		return nil
	}))
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		got, _, err := repo.BookedOn(ctx, ledgerA, f, 10)
		require.NoError(t, err)
		assert.Len(t, got, 1, "its own shop sees it")
		return nil
	}))
}
