//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestInvoiceSendRepo_Integration(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, db, fn)
	}
	invRepo, vatRepo, repo := repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db), repositories.NewInvoiceSendRepo(db)
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	a, b := newReminderShop(t, run), newReminderShop(t, run)
	invA := a.invoice(invRepo, vatRepo, "A-1", now.AddDate(0, 0, 14), nil)
	invB := b.invoice(invRepo, vatRepo, "B-1", now.AddDate(0, 0, 14), nil)

	sentNow, err := invoices.NewSend(invA, invoices.SendRequest{Method: invoices.SendManual}, "user-1", now)
	require.NoError(t, err)
	at := now.Add(time.Hour)
	planned, err := invoices.NewSend(invA, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"a@example.com", "b.c+tag@example.com"},
		Subject: "Factuur {invoice_number}", Body: "Hallo, {customer}", AttachUBL: true, ScheduledFor: &at}, "user-1", now.Add(time.Second))
	require.NoError(t, err)
	later := now.Add(2 * time.Hour)
	plannedB, err := invoices.NewSend(invB, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"b@example.com"}, Subject: "x", ScheduledFor: &later}, "", now)
	require.NoError(t, err)

	a.db(func(ctx context.Context) error {
		sentNow.TenantID, planned.TenantID = a.id, a.id
		require.NoError(t, repo.Create(ctx, sentNow))
		require.NoError(t, repo.Create(ctx, planned))
		require.NotEmpty(t, planned.ID)

		list, err := repo.List(ctx, invA)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, invoices.SendManual, list[0].Method)
		assert.Empty(t, list[0].Recipients)
		got, err := repo.Get(ctx, invA, planned.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"a@example.com", "b.c+tag@example.com"}, got.Recipients)
		assert.Equal(t, "Hallo, {customer}", got.Body)
		assert.True(t, got.AttachUBL)
		assert.True(t, got.Waiting())
		_, err = repo.Get(ctx, invA, "not-an-id")
		assert.ErrorIs(t, err, invoices.ErrSendNotFound)

		inv, err := invRepo.Get(ctx, invA)
		require.NoError(t, err)
		require.NotNil(t, inv.SentAt, "read with the invoice")
		assert.Equal(t, now, *inv.SentAt)
		return nil
	})
	b.db(func(ctx context.Context) error {
		plannedB.TenantID = b.id
		require.NoError(t, repo.Create(ctx, plannedB))
		list, err := repo.List(ctx, invA)
		require.NoError(t, err)
		assert.Empty(t, list, "another shop's sends are invisible")
		return nil
	})

	var due []invoices.SendDue
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		list, err := repo.Due(ctx, at)
		for _, d := range list {
			if d.TenantID == a.id || d.TenantID == b.id {
				due = append(due, d)
			}
		}
		return err
	}))
	assert.Equal(t, []invoices.SendDue{{TenantID: a.id, InvoiceID: invA, SendID: planned.ID}}, due, "only what is due by now")

	a.db(func(ctx context.Context) error {
		planned.MarkSent(at)
		require.NoError(t, repo.Update(ctx, planned))
		got, err := repo.Get(ctx, invA, planned.ID)
		require.NoError(t, err)
		assert.Empty(t, got.Recipients, "the email is forgotten once sent")
		assert.Empty(t, got.Subject)
		assert.Equal(t, at, *got.SentAt)
		inv, err := invRepo.Get(ctx, invA)
		require.NoError(t, err)
		assert.Equal(t, at, *inv.SentAt, "the latest send")
		return nil
	})
	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return db.WithContext(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, recipients, sent_at) VALUES (?, ?, 'email', '{x@example.com}', now())`,
			a.id, invA).Error
	}), "a sent email keeps no addresses")
	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return db.WithContext(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, scheduled_for) VALUES (?, ?, 'manual', now())`,
			a.id, invA).Error
	}), "marking as sent is not planned")
}

// Migration 280 adds sends and email texts; Down drops them.
func TestMigration280_Integration_sends(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tenantID, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	var id string
	require.NoError(t, db.Raw(`INSERT INTO invoice_workflows (tenant_id, name, payment_term_days, is_default) VALUES (?, 'Standard', 14, TRUE) RETURNING id`,
		tenantID).Scan(&id).Error)
	exec(`INSERT INTO invoice_workflow_texts (tenant_id, workflow_id, language, kind, body) VALUES (?, ?, 'nl', 'email_body', 'Hallo')`, tenantID, id)
	var job int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM scheduled_jobs WHERE job_key = 'invoice_scheduled_sends'`).Scan(&job).Error)
	assert.Equal(t, 1, job)

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 279))
	bypass()
	var texts, tables int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM invoice_workflow_texts WHERE workflow_id = ?`, id).Scan(&texts).Error)
	assert.Zero(t, texts, "email texts go")
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_name = 'invoice_sends'`).Scan(&tables).Error)
	assert.Zero(t, tables)
	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
