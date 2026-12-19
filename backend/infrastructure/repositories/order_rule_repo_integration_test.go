//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestOrderRuleRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	flows, repo := repositories.NewWorkflowRepo(db), repositories.NewOrderRuleRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	wf, err := workflows.New(tenantA, workflows.Input{Name: "Standard", PaymentTermDays: 14}, now)
	require.NoError(t, err)
	wfB, err := workflows.New(tenantB, workflows.Input{Name: "Standard", PaymentTermDays: 14}, now)
	require.NoError(t, err)
	inA(func(ctx context.Context) error { return flows.Create(ctx, wf) })
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return flows.Create(ctx, wfB) }))

	pos, err := workflows.NewOrderRule(tenantA, wf.ID, workflows.RuleInput{Name: "POS", Enabled: true, Sources: []string{"pos"},
		TriggerStatus: "completed", Action: "issue", SendEmail: true, Settle: true, HoldZeroVAT: true}, now)
	require.NoError(t, err)
	woo, err := workflows.NewOrderRule(tenantA, wf.ID, workflows.RuleInput{Name: "Woo shipped", Sources: []string{"woocommerce", "bol"},
		PaymentMethods: []string{"ideal", "paypal"}, TriggerStatus: "shipped", Action: "issue"}, now.Add(time.Second))
	require.NoError(t, err)
	other, err := workflows.NewOrderRule(tenantB, wfB.ID, workflows.RuleInput{Name: "POS", Enabled: true, TriggerStatus: "completed", Action: "draft"}, now)
	require.NoError(t, err)

	inA(func(ctx context.Context) error {
		require.NoError(t, repo.CreateRule(ctx, pos))
		return repo.CreateRule(ctx, woo)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return repo.CreateRule(ctx, other) }))

	inA(func(ctx context.Context) error {
		all, err := repo.ListRules(ctx, "")
		require.NoError(t, err)
		require.Len(t, all, 2, "the other shop's rule is invisible")
		assert.Equal(t, "POS", all[0].Name, "oldest first")
		assert.Equal(t, []oms.SalesOrderSource{oms.SalesOrderSourceWooCommerce, oms.SalesOrderSourceBol}, all[1].Sources)
		assert.Equal(t, []string{"ideal", "paypal"}, all[1].PaymentMethods)
		assert.Empty(t, all[0].PaymentMethods)
		assert.True(t, all[0].Settle)
		assert.False(t, all[1].Settle)
		assert.True(t, all[0].SendEmail)
		assert.False(t, all[1].SendEmail)
		assert.True(t, all[0].HoldZeroVAT)
		assert.False(t, all[1].HoldZeroVAT)
		assert.Equal(t, pos.ActiveFrom.Format("2006-01-02"), all[0].ActiveFrom.Format("2006-01-02"))
		assert.Nil(t, all[1].ActiveFrom)

		on, err := repo.EnabledRules(ctx)
		require.NoError(t, err)
		require.Len(t, on, 1)
		assert.Equal(t, pos.ID, on[0].ID)

		require.NoError(t, woo.Revise(workflows.RuleInput{Name: "Woo shipped", Enabled: true, TriggerStatus: "completed", Action: "draft", HoldZeroVAT: true}, now.Add(time.Hour)))
		require.NoError(t, repo.UpdateRule(ctx, woo))
		got, err := repo.GetRule(ctx, woo.ID)
		require.NoError(t, err)
		assert.True(t, got.Enabled)
		assert.Empty(t, got.Sources)
		assert.Equal(t, workflows.RuleDraft, got.Action)
		assert.True(t, got.HoldZeroVAT)

		_, err = repo.GetRule(ctx, other.ID)
		assert.ErrorIs(t, err, workflows.ErrRuleNotFound)
		_, err = repo.PaymentMethods(ctx)
		return err
	})

	dup, _ := workflows.NewOrderRule(tenantA, wf.ID, workflows.RuleInput{Name: "POS", TriggerStatus: "completed", Action: "draft"}, now)
	require.ErrorIs(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error { return repo.CreateRule(ctx, dup) }), workflows.ErrRuleNameTaken)

	inA(func(ctx context.Context) error {
		require.NoError(t, repo.DeleteRule(ctx, pos.ID))
		assert.ErrorIs(t, repo.DeleteRule(ctx, pos.ID), workflows.ErrRuleNotFound)
		require.NoError(t, flows.Delete(ctx, wf.ID))
		left, err := repo.ListRules(ctx, "")
		require.NoError(t, err)
		assert.Empty(t, left, "a workflow's rules go with it")
		return nil
	})
}
