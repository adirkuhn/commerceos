//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestOrderRuleSettings_Integration(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo, bank := repositories.NewOrderRuleRepo(db), repositories.NewBankingRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	var revolut, till, otherShops string
	inA(func(ctx context.Context) error {
		got, err := repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, workflows.RuleSettings{PaymentAccounts: []workflows.PaymentAccount{}}, got, "never saved: none")

		revolut = bankAccount(t, ctx, bank, tenantA, banking.AccountInput{Name: "Revolut merchant", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderRevolut, Currency: "EUR", Active: true}).ID
		till = bankAccount(t, ctx, bank, tenantA, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
		var ledger string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1110', 'Revolut', 'liquid_assets') RETURNING id`, tenantA).Scan(&ledger).Error)
		return tx(ctx).Exec(`UPDATE financial_accounts SET ledger_account_id = ? WHERE id = ?`, ledger, revolut).Error
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		otherShops = bankAccount(t, ctx, bank, tenantB, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
		return nil
	}))

	settings, err := workflows.NewRuleSettings("Kassaverkoop", []workflows.PaymentAccount{
		{PaymentMethod: "Revolut", AccountID: revolut}, {PaymentMethod: "cash", AccountID: till}})
	require.NoError(t, err)
	inA(func(ctx context.Context) error {
		require.NoError(t, repo.SaveRuleSettings(ctx, settings))
		got, err := repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, "Kassaverkoop", got.WalkInName)
		assert.Equal(t, []workflows.PaymentAccount{{PaymentMethod: "cash", AccountID: till}, {PaymentMethod: "Revolut", AccountID: revolut}}, got.PaymentAccounts)

		b, err := repo.PaymentBookingFor(ctx, " revolut ")
		require.NoError(t, err)
		assert.Equal(t, revolut, b.AccountID)
		require.NotNil(t, b.LedgerAccountID, "booked on the account's ledger account")

		b, err = repo.PaymentBookingFor(ctx, "cash")
		require.NoError(t, err)
		assert.Nil(t, b.LedgerAccountID, "not in the books yet")

		_, err = repo.PaymentBookingFor(ctx, "stripe_card")
		assert.ErrorIs(t, err, workflows.ErrRuleNoPaymentAccount)

		// Saved again: replaced, not added to.
		again, _ := workflows.NewRuleSettings("", []workflows.PaymentAccount{{PaymentMethod: "Revolut", AccountID: revolut}})
		require.NoError(t, repo.SaveRuleSettings(ctx, again))
		got, err = repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, "", got.WalkInName)
		assert.Len(t, got.PaymentAccounts, 1)
		return nil
	})

	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		got, err := repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Empty(t, got.PaymentAccounts, "the other shop's settings are invisible")
		_, err = repo.PaymentBookingFor(ctx, "revolut")
		assert.ErrorIs(t, err, workflows.ErrRuleNoPaymentAccount)
		return nil
	}))

	foreign, _ := workflows.NewRuleSettings("", []workflows.PaymentAccount{{PaymentMethod: "cash", AccountID: otherShops}})
	assert.ErrorIs(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error { return repo.SaveRuleSettings(ctx, foreign) }),
		workflows.ErrRulePaymentAccountNotFound, "another shop's account")

	inA(func(ctx context.Context) error {
		require.NoError(t, bank.DeleteAccount(ctx, revolut))
		got, err := repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Empty(t, got.PaymentAccounts, "an account's mapping goes with it")
		return nil
	})
}
