//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/banking"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// seedPaidOrder adds an order of channel paid by method, as its integration
// would.
func seedPaidOrder(t *testing.T, ctx context.Context, db *gorm.DB, warehouseID, channel, method, title string, at time.Time) {
	t.Helper()
	tid := tenant.IDFromContext(ctx)
	order := omsDomain.SalesOrder{TenantID: tid, WarehouseID: warehouseID, CurrencyCode: "EUR", Status: omsDomain.SalesOrderStatusCompleted,
		PaymentMethod: method, PaymentMethodTitle: title, OccurredAt: at, CreatedAt: at, UpdatedAt: at}
	require.NoError(t, repositories.NewSalesOrderRepo(db).Create(ctx, &order))
	require.NoError(t, tx(ctx).Exec(`INSERT INTO sales_order_origins (tenant_id, sales_order_id, origin) VALUES (?, ?, ?)
		ON CONFLICT (sales_order_id) DO UPDATE SET origin = EXCLUDED.origin`, tid, order.ID, channel).Error)
}

// Runs as commerceos_app so RLS applies, like production.
func TestPaymentMethodRepo_Integration(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo, bank := repositories.NewPaymentMethodRepo(db), repositories.NewBankingRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, superDB, ctxA)
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }
	ptr := func(s string) *string { return &s }

	var revolut, till, otherShops string
	monday := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	inA(func(ctx context.Context) error {
		got, err := repo.Methods(ctx)
		require.NoError(t, err)
		assert.Empty(t, got)

		revolut = bankAccount(t, ctx, bank, tenantA, banking.AccountInput{Name: "Revolut merchant", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderRevolut, Currency: "EUR", Active: true}).ID
		till = bankAccount(t, ctx, bank, tenantA, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
		var ledger string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1110', 'Revolut', 'liquid_assets') RETURNING id`, tenantA).Scan(&ledger).Error)
		require.NoError(t, tx(ctx).Exec(`UPDATE financial_accounts SET ledger_account_id = ? WHERE id = ?`, ledger, revolut).Error)

		seedPaidOrder(t, ctx, db, warehouseID, "pos", "card", "", monday)
		seedPaidOrder(t, ctx, db, warehouseID, "pos", "Card", "Card", monday.Add(time.Hour))
		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "card", "Credit card", monday)
		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "bacs", "Bank transfer", monday)
		seedPaidOrder(t, ctx, db, warehouseID, "manual", "", "", monday)
		return nil
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		otherShops = bankAccount(t, ctx, bank, tenantB, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
		return nil
	}))

	inA(func(ctx context.Context) error {
		seen, err := repo.Seen(ctx)
		require.NoError(t, err)
		assert.Equal(t, []paymentmethods.Seen{
			{Channel: "manual", Code: "", Title: "", Orders: 1, LastSeen: monday},
			{Channel: "pos", Code: "Card", Title: "Card", Orders: 2, LastSeen: monday.Add(time.Hour)},
			{Channel: "woocommerce", Code: "bacs", Title: "Bank transfer", Orders: 1, LastSeen: monday},
			{Channel: "woocommerce", Code: "card", Title: "Credit card", Orders: 1, LastSeen: monday},
		}, seen, "per channel, whatever the code's case; the last order's code and title; orders without a method as code \"\"")

		recent, err := repo.Recent(ctx, "pos", "card", 1)
		require.NoError(t, err)
		require.Len(t, recent, 1, "as many as asked")
		assert.Equal(t, monday.Add(time.Hour), recent[0].OccurredAt, "newest first")
		assert.Equal(t, "EUR", recent[0].Currency)
		recent, err = repo.Recent(ctx, "woocommerce", "card", 3)
		require.NoError(t, err)
		assert.Len(t, recent, 1)
		recent, err = repo.Recent(ctx, "pos", "bacs", 3)
		require.NoError(t, err)
		assert.Empty(t, recent, "the webshop's, not the till's")

		accounts, err := repo.Accounts(ctx)
		require.NoError(t, err)
		require.Len(t, accounts, 2)
		assert.Equal(t, paymentmethods.Account{ID: revolut, Name: "Revolut merchant", Kind: "payment_provider", Provider: "revolut", Active: true, LedgerCode: ptr("1110")}, accounts[0])
		assert.Nil(t, accounts[1].LedgerCode, "not in the books yet")

		require.NoError(t, repo.Save(ctx, []paymentmethods.Method{
			{Channel: "pos", Code: "Card", Name: "Card terminal", Kind: paymentmethods.KindCardOnline, AccountID: &revolut},
			{Channel: "pos", Code: "cash", AccountID: &till},
			{Channel: "woocommerce", Code: "bacs", Kind: paymentmethods.KindBankTransfer, NotPaidAtCheckout: true},
		}))
		// Saved again in another case: replaced, the code keeps its first case.
		require.NoError(t, repo.Save(ctx, []paymentmethods.Method{{Channel: "pos", Code: "CARD", Name: "Terminal", AccountID: &revolut}}))
		got, err := repo.Methods(ctx)
		require.NoError(t, err)
		assert.Equal(t, []paymentmethods.Method{
			{Channel: "pos", Code: "Card", Name: "Terminal", AccountID: &revolut},
			{Channel: "pos", Code: "cash", AccountID: &till},
			{Channel: "woocommerce", Code: "bacs", Kind: paymentmethods.KindBankTransfer, NotPaidAtCheckout: true},
		}, got)

		m, err := repo.MethodFor(ctx, "pos", " card ")
		require.NoError(t, err)
		require.NotNil(t, m)
		assert.Equal(t, "Terminal", m.Name)
		m, err = repo.MethodFor(ctx, "woocommerce", "card")
		require.NoError(t, err)
		assert.Nil(t, m, "not set in the webshop")

		b, err := repo.BookingFor(ctx, "pos", " card ")
		require.NoError(t, err)
		assert.Equal(t, revolut, b.AccountID)
		assert.Equal(t, "Terminal", b.Name)
		require.NotNil(t, b.LedgerAccountID, "booked on the account's ledger account")

		_, err = repo.BookingFor(ctx, "woocommerce", "card")
		assert.ErrorIs(t, err, paymentmethods.ErrNoAccount, "the till's card is not the webshop's")

		b, err = repo.BookingFor(ctx, "pos", "cash")
		require.NoError(t, err)
		assert.Nil(t, b.LedgerAccountID)

		b, err = repo.BookingFor(ctx, "woocommerce", "BACS")
		require.NoError(t, err)
		assert.True(t, b.NotPaidAtCheckout)

		// Forgotten (an undo of its first mapping): as if never saved.
		require.NoError(t, repo.Remove(ctx, []paymentmethods.Method{{Channel: "pos", Code: " CASH "}, {Channel: "woocommerce", Code: "never-saved"}}))
		m, err = repo.MethodFor(ctx, "pos", "cash")
		require.NoError(t, err)
		assert.Nil(t, m, "removed")
		got, err = repo.Methods(ctx)
		require.NoError(t, err)
		assert.Len(t, got, 2, "the others stay")
		return nil
	})

	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		got, err := repo.Methods(ctx)
		require.NoError(t, err)
		assert.Empty(t, got, "the other shop's methods are invisible")
		seen, err := repo.Seen(ctx)
		require.NoError(t, err)
		assert.Empty(t, seen)
		recent, err := repo.Recent(ctx, "pos", "card", 3)
		require.NoError(t, err)
		assert.Empty(t, recent)
		_, err = repo.BookingFor(ctx, "pos", "card")
		assert.ErrorIs(t, err, paymentmethods.ErrNoAccount)
		return nil
	}))

	assert.ErrorIs(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return repo.Save(ctx, []paymentmethods.Method{{Channel: "pos", Code: "cash", AccountID: &otherShops}})
	}), paymentmethods.ErrAccountNotFound, "another shop's account")
	assert.ErrorIs(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return repo.Save(ctx, []paymentmethods.Method{{Channel: "pos", Code: "cash", AccountID: ptr("not-an-id")}})
	}), paymentmethods.ErrAccountNotFound)

	inA(func(ctx context.Context) error {
		require.NoError(t, bank.DeleteAccount(ctx, revolut))
		got, err := repo.Methods(ctx)
		require.NoError(t, err)
		assert.Equal(t, paymentmethods.Method{Channel: "pos", Code: "Card", Name: "Terminal"}, got[0], "the method stays, without the account")
		_, err = repo.BookingFor(ctx, "pos", "card")
		assert.ErrorIs(t, err, paymentmethods.ErrNoAccount)
		return nil
	})
}
