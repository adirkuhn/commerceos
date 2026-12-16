//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestWorkflowRepo_Integration(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewWorkflowRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	mk := func(tenantID, name string, texts map[string]string) *workflows.Workflow {
		w, err := workflows.New(tenantID, workflows.Input{Name: name, PaymentTermDays: 30, PaymentTexts: texts}, now)
		require.NoError(t, err)
		return w
	}
	standard := mk(tenantA, "Standard", nil)
	standard.IsDefault = true
	wholesale := mk(tenantA, "Wholesale", map[string]string{"nl": "Betaal {amount}.", "en": "Pay {amount}."})
	other := mk(tenantB, "Other shop", nil)
	other.IsDefault = true
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	inA(func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, wholesale))
		return repo.Create(ctx, standard)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return repo.Create(ctx, other) }))

	inA(func(ctx context.Context) error {
		list, err := repo.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 2, "the other shop's workflow is invisible")
		assert.Equal(t, "Standard", list[0].Name, "by name")
		assert.True(t, list[0].IsDefault)
		assert.Equal(t, map[string]string{"nl": "Betaal {amount}.", "en": "Pay {amount}."}, list[1].PaymentTexts)
		_, err = repo.Get(ctx, other.ID)
		assert.ErrorIs(t, err, workflows.ErrNotFound)

		require.NoError(t, wholesale.Revise(workflows.Input{Name: "Wholesale B2B", PaymentTermDays: 45,
			PaymentTexts:     map[string]string{"pt-BR": "Pague {amount}.", "en": "Pay {unpaid}."},
			PaidPaymentTexts: map[string]string{"nl": "Al betaald."}, PaidEmailSubjects: map[string]string{"en": "Paid {invoice_number}"},
			PaidEmailBodies: map[string]string{"pt-BR": "Fatura paga."}}, now.Add(time.Minute)))
		require.NoError(t, repo.Update(ctx, wholesale))
		got, err := repo.Get(ctx, wholesale.ID)
		require.NoError(t, err)
		assert.Equal(t, "Wholesale B2B", got.Name)
		assert.Equal(t, 45, got.PaymentTermDays)
		assert.Equal(t, map[string]string{"pt-BR": "Pague {amount}.", "en": "Pay {unpaid}."}, got.PaymentTexts, "nl dropped")
		assert.Equal(t, map[string]string{"nl": "Al betaald."}, got.PaidPaymentTexts, "paid texts kept")
		assert.Equal(t, map[string]string{"en": "Paid {invoice_number}"}, got.PaidEmailSubjects)
		assert.Equal(t, map[string]string{"pt-BR": "Fatura paga."}, got.PaidEmailBodies)

		require.NoError(t, repo.SetDefault(ctx, wholesale.ID))
		list, err = repo.List(ctx)
		require.NoError(t, err)
		assert.False(t, list[0].IsDefault)
		assert.True(t, list[1].IsDefault, "only one default")
		assert.ErrorIs(t, repo.SetDefault(ctx, other.ID), workflows.ErrNotFound)

		require.NoError(t, repo.Delete(ctx, standard.ID))
		assert.ErrorIs(t, repo.Delete(ctx, standard.ID), workflows.ErrNotFound)
		return nil
	})
}

func TestWorkflowRepo_Integration_nameTaken(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewWorkflowRepo(db)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC()
	first, err := workflows.New(tenantID, workflows.Input{Name: "Retail"}, now)
	require.NoError(t, err)
	again, err := workflows.New(tenantID, workflows.Input{Name: "retail"}, now)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, first) }))

	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, again) })

	assert.ErrorIs(t, err, workflows.ErrNameTaken, "names are unique regardless of case")
}

// Migration 275 adds workflows; a deleted one leaves the invoices that
// followed it on the default, and Down removes it all.
func TestMigration275_Integration_workflows(t *testing.T) {
	pool, dsn := newIntegrationDBAndDSN(t)
	tenantID, _ := newTestTenant()
	require.NoError(t, pool.Connection(func(db *gorm.DB) error {
		migration275Checks(t, db, tenantID)
		return nil
	}))

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 274))
	var columns int
	require.NoError(t, pool.Raw(`SELECT COUNT(*) FROM information_schema.columns
		WHERE column_name = 'workflow_id' AND table_name IN ('customers', 'invoices', 'recurring_invoices')`).Scan(&columns).Error)
	assert.Zero(t, columns)
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 275))
}

// migration275Checks runs on one connection, so the session's RLS bypass
// holds throughout.
func migration275Checks(t *testing.T, conn *gorm.DB, tenantID string) {
	db := conn.Session(&gorm.Session{NewDB: true})
	exec := func(q string, args ...any) {
		require.NoError(t, db.Session(&gorm.Session{NewDB: true}).Exec(q, args...).Error, q)
	}
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	var id string
	require.NoError(t, db.Session(&gorm.Session{NewDB: true}).Raw(`INSERT INTO invoice_workflows (tenant_id, name, payment_term_days, is_default) VALUES (?, 'A', 14, true) RETURNING id`,
		tenantID).Scan(&id).Error)
	exec(`INSERT INTO invoice_workflow_texts (tenant_id, workflow_id, language, kind, body) VALUES (?, ?, 'nl', 'payment', 'Betaal.')`, tenantID, id)
	assert.Error(t, db.Session(&gorm.Session{NewDB: true}).Exec(`INSERT INTO invoice_workflows (tenant_id, name, payment_term_days, is_default) VALUES (?, 'B', 14, true)`, tenantID).Error,
		"one default per shop")
	assert.Error(t, db.Session(&gorm.Session{NewDB: true}).Exec(`INSERT INTO invoice_workflow_texts (tenant_id, workflow_id, language, kind, body) VALUES (?, ?, 'de', 'payment', 'x')`,
		tenantID, id).Error, "a known language only")
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`DELETE FROM invoice_workflows WHERE id = ?`, id)
	var texts int
	require.NoError(t, db.Session(&gorm.Session{NewDB: true}).Raw(`SELECT COUNT(*) FROM invoice_workflow_texts WHERE workflow_id = ?`, id).Scan(&texts).Error)
	assert.Zero(t, texts, "texts go with their workflow")
}
