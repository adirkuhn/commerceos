//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// reminderShop is a shop's data for the reminder tests, stored as the app
// role so RLS applies.
type reminderShop struct {
	t   *testing.T
	ctx context.Context
	id  string
	db  func(fn func(ctx context.Context) error)
}

func newReminderShop(t *testing.T, run func(ctx context.Context, fn func(ctx context.Context) error) error) reminderShop {
	id, ctx := newTestTenant()
	s := reminderShop{t: t, ctx: ctx, id: id}
	s.db = func(fn func(ctx context.Context) error) { require.NoError(t, run(ctx, fn)) }
	return s
}

func (s reminderShop) workflow(repo *repositories.WorkflowRepo, name string, isDefault bool, r *workflows.Reminders) *workflows.Workflow {
	w, err := workflows.New(s.id, workflows.Input{Name: name, PaymentTermDays: 14, Reminders: r,
		ReminderSubjects: map[string]string{"nl": "Herinnering {invoice_number}"}, ReminderBodies: map[string]string{"en": "Late by {days_overdue} days."}},
		time.Now().UTC())
	require.NoError(s.t, err)
	w.IsDefault = isDefault
	s.db(func(ctx context.Context) error { return repo.Create(ctx, w) })
	return w
}

// invoice stores an issued invoice (a draft when number is "") due on due.
func (s reminderShop) invoice(repo *repositories.InvoiceRepo, vat *repositories.VATCodeRepo, number string, due time.Time, workflowID *string) string {
	var id string
	s.db(func(ctx context.Context) error {
		vatID := seedVATCode(s.t, ctx, *vat, s.id)
		inv := &invoices.Invoice{TenantID: s.id, Status: invoices.Draft, Currency: "EUR", Language: "nl", PaymentTermDays: 14, WorkflowID: workflowID,
			BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
			Lines: []invoices.Line{{Description: "Coffee", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &vatID, VATRateBasisPoints: 2100}}}
		if number != "" {
			require.NoError(s.t, inv.Issue(number, due.AddDate(0, 0, -14)))
		}
		require.NoError(s.t, repo.Create(ctx, inv))
		id = inv.ID
		return nil
	})
	return id
}

func TestInvoiceReminderRepo_Integration(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, db, fn)
	}
	wfRepo, invRepo, vatRepo := repositories.NewWorkflowRepo(db), repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db)
	repo := repositories.NewInvoiceReminderRepo(db)
	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	late := today.AddDate(0, 0, -30)
	on := &workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 7, RepeatDays: 14, Max: 2}}

	a, b := newReminderShop(t, run), newReminderShop(t, run)
	a.workflow(wfRepo, "Standard", true, nil)
	reminding := a.workflow(wfRepo, "Reminding", false, on)
	b.workflow(wfRepo, "Standard", true, on)

	due := a.invoice(invRepo, vatRepo, "A-1", late, &reminding.ID)
	a.invoice(invRepo, vatRepo, "A-2", late, nil)            // the default sends none
	a.invoice(invRepo, vatRepo, "A-3", today, &reminding.ID) // due today: not late
	allSent := a.invoice(invRepo, vatRepo, "A-4", late, &reminding.ID)
	a.invoice(invRepo, vatRepo, "", late, &reminding.ID)   // a draft
	other := b.invoice(invRepo, vatRepo, "B-1", late, nil) // the default reminds

	a.db(func(ctx context.Context) error {
		for n := 1; n <= 2; n++ {
			r := &invoices.Reminder{TenantID: a.id, InvoiceID: allSent, Number: n, SentAt: late.AddDate(0, 0, 7*n), Manual: n == 1}
			require.NoError(t, repo.Create(ctx, r))
			require.NotEmpty(t, r.ID)
		}
		return nil
	})
	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return repo.Create(ctx, &invoices.Reminder{TenantID: a.id, InvoiceID: allSent, Number: 2, SentAt: today})
	}), "each number once")
	a.db(func(ctx context.Context) error {
		list, err := repo.List(ctx, allSent)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, 1, list[0].Number)
		assert.True(t, list[0].Manual)
		assert.Equal(t, late.AddDate(0, 0, 14), list[1].SentAt)

		got, err := invRepo.Get(ctx, allSent)
		require.NoError(t, err)
		assert.Equal(t, 2, got.RemindersSent, "read with the invoice")

		w, err := wfRepo.Get(ctx, reminding.ID)
		require.NoError(t, err)
		assert.Equal(t, *on, w.Reminders)
		assert.Equal(t, map[string]string{"nl": "Herinnering {invoice_number}"}, w.ReminderSubjects)
		assert.Equal(t, map[string]string{"en": "Late by {days_overdue} days."}, w.ReminderBodies)
		assert.Empty(t, w.PaymentTexts, "each kind of text apart")
		return nil
	})
	b.db(func(ctx context.Context) error {
		list, err := repo.List(ctx, allSent)
		require.NoError(t, err)
		assert.Empty(t, list, "another shop's reminders are invisible")
		return nil
	})

	var found []invoices.ReminderCandidate
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		list, err := repo.Candidates(ctx, today)
		for _, c := range list {
			if c.TenantID == a.id || c.TenantID == b.id {
				found = append(found, c)
			}
		}
		return err
	}))
	assert.ElementsMatch(t, []invoices.ReminderCandidate{{TenantID: a.id, InvoiceID: due}, {TenantID: b.id, InvoiceID: other}}, found,
		fmt.Sprintf("late, issued, by a workflow that reminds and has not sent them all (a=%s b=%s)", a.id, b.id))
}

// Migration 277 adds reminders; Down drops them and the reminder texts.
func TestMigration277_Integration_reminders(t *testing.T) {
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
	var w struct {
		RemindersOn        bool
		ReminderFirstDays  int
		ReminderRepeatDays int
		ReminderMax        int
	}
	require.NoError(t, db.Raw(`SELECT reminders_on, reminder_first_days, reminder_repeat_days, reminder_max FROM invoice_workflows WHERE id = ?`, id).Scan(&w).Error)
	assert.False(t, w.RemindersOn, "off unless switched on")
	assert.Equal(t, []int{7, 14, 3}, []int{w.ReminderFirstDays, w.ReminderRepeatDays, w.ReminderMax})
	assert.Error(t, db.Exec(`UPDATE invoice_workflows SET reminder_max = 11 WHERE id = ?`, id).Error, "at most ten")
	bypass()
	exec(`INSERT INTO invoice_workflow_texts (tenant_id, workflow_id, language, kind, body) VALUES (?, ?, 'nl', 'reminder_body', 'Betaal.')`, tenantID, id)
	var job int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM scheduled_jobs WHERE job_key = 'invoice_reminders'`).Scan(&job).Error)
	assert.Equal(t, 1, job, "the daily job is there")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 276))
	bypass()
	var texts, tables int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM invoice_workflow_texts WHERE workflow_id = ?`, id).Scan(&texts).Error)
	assert.Zero(t, texts, "reminder texts go")
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_name = 'invoice_reminders'`).Scan(&tables).Error)
	assert.Zero(t, tables)
	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}

// An issued invoice moved to another workflow is reminded by that one's
// schedule from then on.
func TestInvoiceReminderRepo_Integration_followsAMovedInvoice(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, db, fn)
	}
	wfRepo, invRepo, vatRepo := repositories.NewWorkflowRepo(db), repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db)
	repo := repositories.NewInvoiceReminderRepo(db)
	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	on := &workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 7, RepeatDays: 14, Max: 2}}
	a := newReminderShop(t, run)
	a.workflow(wfRepo, "Standard", true, nil)
	reminding := a.workflow(wfRepo, "Reminding", false, on)
	quiet := a.workflow(wfRepo, "Quiet", false, nil)
	inv := a.invoice(invRepo, vatRepo, "A-1", today.AddDate(0, 0, -30), &quiet.ID)
	candidates := func() []string {
		var ids []string
		require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
			list, err := repo.Candidates(ctx, today)
			for _, c := range list {
				if c.TenantID == a.id {
					ids = append(ids, c.InvoiceID)
				}
			}
			return err
		}))
		return ids
	}
	move := func(to *string) {
		a.db(func(ctx context.Context) error {
			got, err := invRepo.Get(ctx, inv)
			require.NoError(t, err)
			got.WorkflowID = to
			return invRepo.Update(ctx, got)
		})
	}

	assert.Empty(t, candidates(), "its workflow sends no reminders")
	move(&reminding.ID)
	assert.Equal(t, []string{inv}, candidates(), "moved to one that does")
	move(nil)
	assert.Empty(t, candidates(), "back to the default, which does not")
}
