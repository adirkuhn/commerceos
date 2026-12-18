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

func TestBankingMatch_PaymentsAndAllocationsMakeTheState(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	invRepo := repositories.NewInvoiceRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	var mainID, inID string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var cost, invoiceID, docID, customerID, supplierID string
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '4100', 'Office', 'expenses') RETURNING id`, &cost, tid)
		raw(`INSERT INTO customers (tenant_id, email, first_name, iban) VALUES (?, 'jan@example.com', 'Jan', 'NL91ABNA0417164300') RETURNING id`, &customerID, tid)
		raw(`INSERT INTO suppliers (tenant_id, name, iban) VALUES (?, 'Example Cloud Ltd', 'NL20INGB0001234567') RETURNING id`, &supplierID, tid)
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date, customer_id)
			VALUES (?, 'issued', '2026-0001', 'EUR', 'en', 'Jan Voorbeeld', ?, ?, ?) RETURNING id`, &invoiceID, tid, day, day, customerID)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-55821', ?, 'EUR') RETURNING id`, &docID, tid, supplierID, day)

		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		cash := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
		in := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day, AmountMinor: 20000, CounterpartyName: "Jan Voorbeeld",
			CounterpartyIBAN: "NL91ABNA0417164300", Source: banking.SourceManual}
		out := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day, AmountMinor: -6050, Source: banking.SourceManual}
		require.NoError(t, repo.CreateTransaction(ctx, in))
		require.NoError(t, repo.CreateTransaction(ctx, out))

		// An invoice payment and an allocation from the money in.
		p := invoices.Payment{InvoiceID: invoiceID, PaidOn: day, AmountMinor: 12100, BankTransactionID: &in.ID, BankLink: "auto"}
		require.NoError(t, invRepo.AddPayment(ctx, &p))
		require.NoError(t, repo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: in.ID, AmountMinor: 2000,
			CounterAccountID: &cash.ID, Via: banking.ViaManual}))
		// An incoming document payment from the money out.
		dp := incoming.Payment{DocumentID: docID, PaidOn: day, AmountMinor: 6050, BankTransactionID: &out.ID, BankLink: "manual"}
		require.NoError(t, docRepo.AddPayment(ctx, &dp))

		got, err := repo.LockTransaction(ctx, in.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(14100), got.LinkedMinor)
		assert.Equal(t, banking.Partly, got.State())
		got, err = repo.GetTransaction(ctx, out.ID)
		require.NoError(t, err)
		assert.Equal(t, banking.Matched, got.State())

		_, total, err := repo.ListTransactions(ctx, banking.Filter{State: "open"})
		require.NoError(t, err)
		assert.Equal(t, 1, total)
		_, total, err = repo.ListTransactions(ctx, banking.Filter{State: "matched"})
		require.NoError(t, err)
		assert.Equal(t, 1, total)

		pays, err := repo.Payments(ctx, in.ID)
		require.NoError(t, err)
		require.Len(t, pays, 1)
		assert.Equal(t, "2026-0001", pays[0].Label)
		assert.Equal(t, banking.ViaAuto, pays[0].Via)
		pays, err = repo.Payments(ctx, out.ID)
		require.NoError(t, err)
		require.Len(t, pays, 1)
		assert.Equal(t, int64(-6050), pays[0].AmountMinor, "with the transaction's sign")

		links, err := repo.PaidLinks(ctx, []string{p.ID, dp.ID})
		require.NoError(t, err)
		assert.Len(t, links, 2)
		assert.Equal(t, "Main", links[0].AccountName)

		inv, err := invRepo.Get(ctx, invoiceID)
		require.NoError(t, err)
		require.NotNil(t, inv.Payments[0].BankTransactionID)
		assert.Equal(t, in.ID, *inv.Payments[0].BankTransactionID)

		// The transfer moves the money to the till.
		s, err := repo.GetAccount(ctx, cash.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(-2000), s.BalanceMinor, "money moved from the till into the bank")

		ibans, err := repo.CustomerIBANs(ctx, []string{customerID})
		require.NoError(t, err)
		assert.Equal(t, "NL91ABNA0417164300", ibans[customerID])
		ibans, err = repo.SupplierIBANs(ctx, []string{supplierID})
		require.NoError(t, err)
		assert.Equal(t, "NL20INGB0001234567", ibans[supplierID])

		// Categories used before by the same counterparty.
		require.NoError(t, repo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: in.ID, AmountMinor: 100,
			LedgerAccountID: &cost, Via: banking.ViaManual}))
		used, err := repo.CategoriesUsed(ctx, "NL91ABNA0417164300", "", 3)
		require.NoError(t, err)
		require.Len(t, used, 1)
		assert.Equal(t, cost, used[0].LedgerAccountID)

		mainID, inID = main.ID, in.ID
		return nil
	}))

	// A transfer to the transaction's own account is refused.
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return repo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: inID, AmountMinor: 1, CounterAccountID: &mainID, Via: banking.ViaManual})
	})
	assert.ErrorIs(t, err, banking.ErrTransferSameAccount)
}

func TestBankingMatch_RulesAndPayouts(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	var dupCost string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var cost string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '4100', 'Fees', 'expenses') RETURNING id`, tid).Scan(&cost).Error)

		r, err := banking.NewRule(tid, banking.RuleInput{Name: "Fees", DescriptionContains: "fee", LedgerAccountID: &cost, Active: true}, time.Now())
		require.NoError(t, err)
		require.NoError(t, repo.CreateRule(ctx, r))
		r.Auto = true
		require.NoError(t, repo.UpdateRule(ctx, r))
		got, err := repo.GetRule(ctx, r.ID)
		require.NoError(t, err)
		assert.True(t, got.Auto)
		list, err := repo.ListRules(ctx)
		require.NoError(t, err)
		assert.Len(t, list, 1)

		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		stripe := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Stripe", Kind: banking.KindPaymentProvider, Provider: banking.ProviderStripe, Currency: "EUR", Active: true})
		_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		order := func(number, provider string, paid time.Time, total int64) {
			require.NoError(t, tx(ctx).Exec(`INSERT INTO sales_orders (tenant_id, number, warehouse_id, currency_code, status, date_paid,
				payment_provider, total_minor_units, occurred_at, created_at, updated_at)
				VALUES (?, ?, ?, 'EUR', 'completed', ?, ?, ?, NOW(), NOW(), NOW())`, tid, number, warehouseID, paid, provider, total).Error)
		}
		order("CO-1", "stripe", day.AddDate(0, 0, -5), 5000)
		order("CO-2", "stripe", day.AddDate(0, 0, -1), 5000)
		order("CO-3", "revolut", day.AddDate(0, 0, -1), 7000)

		payout := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day, AmountMinor: 9700, Source: banking.SourceManual}
		require.NoError(t, repo.CreateTransaction(ctx, payout))
		orders, err := repo.ProviderOrders(ctx, *stripe, nil, day)
		require.NoError(t, err)
		assert.Len(t, orders, 2, "only Stripe's")

		s, err := repo.GetAccount(ctx, stripe.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(0), s.BalanceMinor, "orders are not booked: they do not make the balance")

		require.NoError(t, repo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: payout.ID, AmountMinor: 9700,
			CounterAccountID: &stripe.ID, Via: banking.ViaManual}))
		s, err = repo.GetAccount(ctx, stripe.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(-9700), s.BalanceMinor, "without a ledger account, less what it paid out")
		assert.Equal(t, 1, s.Transactions, "the payout counts")

		next := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day.AddDate(0, 0, 7), AmountMinor: 100, Source: banking.SourceManual}
		require.NoError(t, repo.CreateTransaction(ctx, next))
		last, err := repo.LastPayoutBefore(ctx, stripe.ID, next.ID, next.BookingDate)
		require.NoError(t, err)
		require.NotNil(t, last)
		assert.Equal(t, day, *last)
		orders, err = repo.ProviderOrders(ctx, *stripe, last, next.BookingDate)
		require.NoError(t, err)
		assert.Empty(t, orders, "orders before the previous payout are covered by it")
		none, err := repo.LastPayoutBefore(ctx, stripe.ID, payout.ID, day)
		require.NoError(t, err)
		assert.Nil(t, none)

		require.NoError(t, repo.DeleteRule(ctx, r.ID))
		assert.ErrorIs(t, repo.DeleteRule(ctx, r.ID), banking.ErrRuleNotFound)
		dupCost = cost
		return nil
	}))

	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for _, name := range []string{"Twice", "Twice"} {
			r, err := banking.NewRule(tid, banking.RuleInput{Name: name, DescriptionContains: "x", LedgerAccountID: &dupCost}, time.Now())
			require.NoError(t, err)
			if err := repo.CreateRule(ctx, r); err != nil {
				return err
			}
		}
		return nil
	})
	assert.ErrorIs(t, err, banking.ErrRuleNameTaken)
}
