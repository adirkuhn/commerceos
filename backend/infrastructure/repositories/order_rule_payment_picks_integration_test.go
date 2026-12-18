//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A rule's picks by the shop's payment methods: kinds, accounts and paid
// at checkout are kept; an account that goes takes its pick with it.
func TestOrderRuleRepo_Integration_paymentPicks(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	flows, repo, bank := repositories.NewWorkflowRepo(db), repositories.NewOrderRuleRepo(db), repositories.NewBankingRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	now := time.Now().UTC()
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	var stripe, revolut, foreign string
	wf, err := workflows.New(tenantA, workflows.Input{Name: "Standard", PaymentTermDays: 14}, now)
	require.NoError(t, err)
	inA(func(ctx context.Context) error {
		stripe = bankAccount(t, ctx, bank, tenantA, banking.AccountInput{Name: "Stripe", Kind: banking.KindPaymentProvider, Provider: banking.ProviderStripe, Currency: "EUR", Active: true}).ID
		revolut = bankAccount(t, ctx, bank, tenantA, banking.AccountInput{Name: "Revolut", Kind: banking.KindPaymentProvider, Provider: banking.ProviderRevolut, Currency: "EUR", Active: true}).ID
		return flows.Create(ctx, wf)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		foreign = bankAccount(t, ctx, bank, tenantB, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
		return nil
	}))

	rule, err := workflows.NewOrderRule(tenantA, wf.ID, workflows.RuleInput{Name: "Paid online", Enabled: true, TriggerStatus: "processing", Action: "issue",
		PaymentKinds: []string{"card_online"}, PaymentAccounts: []string{stripe, revolut}, PaidAtCheckout: true}, now)
	require.NoError(t, err)
	inA(func(ctx context.Context) error {
		require.NoError(t, repo.CreateRule(ctx, rule))
		got, err := repo.GetRule(ctx, rule.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"card_online"}, got.PaymentKinds)
		assert.ElementsMatch(t, []string{stripe, revolut}, got.PaymentAccounts)
		assert.True(t, got.PaidAtCheckout)

		require.NoError(t, rule.Revise(workflows.RuleInput{Name: "Paid online", Enabled: true, TriggerStatus: "processing", Action: "issue",
			PaymentAccounts: []string{revolut}}, now))
		require.NoError(t, repo.UpdateRule(ctx, rule))
		list, err := repo.EnabledRules(ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, []string{revolut}, list[0].PaymentAccounts, "replaced, not added to")
		assert.Empty(t, list[0].PaymentKinds)
		assert.False(t, list[0].PaidAtCheckout)
		return nil
	})

	require.NoError(t, rule.Revise(workflows.RuleInput{Name: "Paid online", Enabled: true, TriggerStatus: "processing", Action: "issue",
		PaymentAccounts: []string{foreign}}, now))
	assert.ErrorIs(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error { return repo.UpdateRule(ctx, rule) }),
		workflows.ErrRulePaymentAccountNotFound, "another shop's account")

	inA(func(ctx context.Context) error {
		require.NoError(t, bank.DeleteAccount(ctx, revolut))
		got, err := repo.GetRule(ctx, rule.ID)
		require.NoError(t, err)
		assert.Empty(t, got.PaymentAccounts, "an account's pick goes with it")
		return nil
	})
}
