//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"sync"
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
		mustCreateSend(t, ctx, repo, sentNow)
		mustCreateSend(t, ctx, repo, planned)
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
		mustCreateSend(t, ctx, repo, plannedB)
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
		claimed, err := repo.Claim(ctx, invA, planned.ID, at)
		require.NoError(t, err)
		require.NotNil(t, claimed, "due, so taken")
		assert.Equal(t, []string{"a@example.com", "b.c+tag@example.com"}, claimed.Recipients, "taken with its email")
		again, err := repo.Claim(ctx, invA, planned.ID, at)
		require.NoError(t, err)
		assert.Nil(t, again, "taken once")
		planned = claimed
		planned.AsSent("Factuur 2026-0001", "Hallo, Example Supplies B.V.")
		planned.MarkSent(at)
		require.NoError(t, repo.Update(ctx, planned))
		got, err := repo.Get(ctx, invA, planned.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"a@example.com", "b.c+tag@example.com"}, got.Recipients, "the email is kept once sent")
		assert.Equal(t, "Factuur 2026-0001", got.Subject, "as it went out")
		assert.Equal(t, "Hallo, Example Supplies B.V.", got.Body)
		assert.Equal(t, at, *got.SentAt)
		inv, err := invRepo.Get(ctx, invA)
		require.NoError(t, err)
		assert.Equal(t, at, *inv.SentAt, "the latest send")
		return nil
	})
	assert.NoError(t, run(a.ctx, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, recipients, subject, body, sent_at) VALUES (?, ?, 'email', '{x@example.com}', 'Factuur', '', now())`,
			a.id, invA).Error
	}), "a sent email keeps its addresses")
	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, recipients, sent_at) VALUES (?, ?, 'manual', '{x@example.com}', now())`,
			a.id, invA).Error
	}), "marking as sent keeps no addresses")
	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, recipients, scheduled_for, cancelled_at) VALUES (?, ?, 'email', '{x@example.com}', now(), now())`,
			a.id, invA).Error
	}), "a cancelled email keeps no addresses")
	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, scheduled_for) VALUES (?, ?, 'manual', now())`,
			a.id, invA).Error
	}), "marking as sent is not planned")
}

func mustCreateSend(t *testing.T, ctx context.Context, repo *repositories.InvoiceSendRepo, s *invoices.Send) {
	t.Helper()
	prev, err := repo.Create(ctx, s)
	require.NoError(t, err)
	require.Nil(t, prev, "a new send")
	require.NotEmpty(t, s.ID)
}

// An invoice is emailed once: a repeat of the same action (its key) gets
// the first send back, two scheduler runs take a planned email once, a
// taken email cannot be cancelled, and an ended send ends once.
func TestInvoiceSendRepo_Integration_sendsOnce(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error { return tenant.WithTenant(ctx, db, fn) }
	invRepo, vatRepo, repo := repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db), repositories.NewInvoiceSendRepo(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	a, b := newReminderShop(t, run), newReminderShop(t, run)
	invA := a.invoice(invRepo, vatRepo, "A-1", now.AddDate(0, 0, 14), nil)
	invB := b.invoice(invRepo, vatRepo, "B-1", now.AddDate(0, 0, 14), nil)
	send := func(invoiceID, key string, scheduled *time.Time) *invoices.Send {
		s, err := invoices.NewSend(invoiceID, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"a@example.com"},
			Subject: "Factuur", ScheduledFor: scheduled, IdempotencyKey: key}, "user-1", now)
		require.NoError(t, err)
		return s
	}

	t.Run("a double click emails once", func(t *testing.T) {
		emails := 0
		var mu sync.Mutex
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				s := send(invA, "click-1", nil)
				var prev *invoices.Send
				assert.NoError(t, run(a.ctx, func(ctx context.Context) error {
					s.TenantID = a.id
					var err error
					prev, err = repo.Create(ctx, s)
					return err
				}))
				if prev == nil { // kept here: this one emails (the fake mailer)
					mu.Lock()
					emails++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		assert.Equal(t, 1, emails)
		a.db(func(ctx context.Context) error {
			list, err := repo.List(ctx, invA)
			require.NoError(t, err)
			require.Len(t, list, 1)
			assert.Equal(t, "click-1", list[0].IdempotencyKey)
			assert.True(t, list[0].Sending(), "taken, not yet ended")
			return nil
		})
	})

	t.Run("keys are the shop's own", func(t *testing.T) {
		b.db(func(ctx context.Context) error {
			s := send(invB, "click-1", nil)
			s.TenantID = b.id
			mustCreateSend(t, ctx, repo, s)
			return nil
		})
	})

	t.Run("two scheduler runs take a planned email once", func(t *testing.T) {
		at := now.Add(time.Minute)
		planned := send(invA, "", &at)
		a.db(func(ctx context.Context) error {
			planned.TenantID = a.id
			mustCreateSend(t, ctx, repo, planned)
			return nil
		})
		taken := make(chan bool, 2)
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var got *invoices.Send
				assert.NoError(t, run(a.ctx, func(ctx context.Context) error {
					var err error
					got, err = repo.Claim(ctx, invA, planned.ID, at)
					return err
				}))
				taken <- got != nil
			}()
		}
		wg.Wait()
		close(taken)
		n := 0
		for ok := range taken {
			if ok {
				n++
			}
		}
		assert.Equal(t, 1, n)

		a.db(func(ctx context.Context) error {
			got, err := repo.Get(ctx, invA, planned.ID)
			require.NoError(t, err)
			assert.ErrorIs(t, got.Cancel(at), invoices.ErrSendNotWaiting, "read after the claim it is going")
			// A copy read before the claim still looks waiting; the table refuses it.
			cancel := *planned
			cancel.ClaimedAt = nil
			require.NoError(t, cancel.Cancel(at))
			assert.ErrorIs(t, repo.Update(ctx, &cancel), invoices.ErrSendNotWaiting, "too late: it is going")
			return nil
		})
	})

	t.Run("a failed email ends once and keeps its email", func(t *testing.T) {
		at := now.Add(2 * time.Minute)
		planned := send(invA, "", &at)
		a.db(func(ctx context.Context) error {
			planned.TenantID = a.id
			mustCreateSend(t, ctx, repo, planned)
			claimed, err := repo.Claim(ctx, invA, planned.ID, at)
			require.NoError(t, err)
			require.NotNil(t, claimed)
			claimed.MarkFailed(at, errors.New("550 mailbox unavailable"))
			require.NoError(t, repo.Update(ctx, claimed))
			got, err := repo.Get(ctx, invA, planned.ID)
			require.NoError(t, err)
			assert.NotNil(t, got.FailedAt)
			assert.Equal(t, "550 mailbox unavailable", got.Error, "and why")
			assert.Equal(t, planned.Recipients, got.Recipients, "a failed email is kept")
			claimed.MarkSent(at)
			assert.ErrorIs(t, repo.Update(ctx, claimed), invoices.ErrSendNotWaiting, "ended once")
			return nil
		})
		var due []invoices.SendDue
		require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
			var err error
			due, err = repo.Due(ctx, at.Add(time.Hour))
			return err
		}))
		for _, d := range due {
			assert.NotEqual(t, planned.ID, d.SendID, "never tried again by itself")
		}
	})

	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, claimed_at) VALUES (?, ?, 'manual', now())`,
			a.id, invA).Error
	}), "only an email is taken for sending")
	assert.Error(t, run(a.ctx, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, failed_at, scheduled_for, recipients) VALUES (?, ?, 'email', now(), now(), '{x@example.com}')`,
			a.id, invA).Error
	}), "only a taken email fails")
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

// Migration 308 adds the claim, failure and key to all three send tables;
// Down drops them, and with them the sends that never ended as sent.
func TestMigration308_Integration_sendOnce(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tenantID, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	invRepo, vatRepo := repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db)
	shop := reminderShop{t: t, ctx: tenant.WithTenantID(context.Background(), tenantID), id: tenantID}
	shop.db = func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(shop.ctx, db, fn)) }
	inv := shop.invoice(invRepo, vatRepo, "M-1", time.Now().AddDate(0, 0, 14), nil)
	bypass()
	exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, sent_at, idempotency_key) VALUES (?, ?, 'manual', now(), 'k-1')`, tenantID, inv)
	exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, claimed_at) VALUES (?, ?, 'email', now())`, tenantID, inv)
	assert.Error(t, db.Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, sent_at, idempotency_key) VALUES (?, ?, 'manual', now(), 'k-1')`,
		tenantID, inv).Error, "a key is used once per shop")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 307))
	bypass()
	var left int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM invoice_sends WHERE invoice_id = ?`, inv).Scan(&left).Error)
	assert.Equal(t, 1, left, "the send that never ended goes; the sent one stays")
	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}

func TestInvoiceSendRepo_Integration_retextWaiting(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, db, fn)
	}
	invRepo, vatRepo, repo := repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db), repositories.NewInvoiceSendRepo(db)
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	a, b := newReminderShop(t, run), newReminderShop(t, run)
	inv := a.invoice(invRepo, vatRepo, "A-1", now.AddDate(0, 0, 14), nil)
	other := a.invoice(invRepo, vatRepo, "A-2", now.AddDate(0, 0, 14), nil)
	invB := b.invoice(invRepo, vatRepo, "B-1", now.AddDate(0, 0, 14), nil)
	from := invoices.EmailText{Subject: "Invoice {invoice_number}", Body: "Please pay."}
	to := invoices.EmailText{Subject: "Shop invoice {invoice_number}", Body: "Please pay the shop."}
	at := now.Add(time.Hour)
	plan := func(ctx context.Context, shop, invoiceID, subject, body string) *invoices.Send {
		snd, err := invoices.NewSend(invoiceID, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"a@example.com"},
			Subject: subject, Body: body, ScheduledFor: &at}, "user-1", now)
		require.NoError(t, err)
		snd.TenantID = shop
		mustCreateSend(t, ctx, repo, snd)
		return snd
	}
	var waiting, edited, claimed, otherInvoice, sent *invoices.Send
	a.db(func(ctx context.Context) error {
		waiting = plan(ctx, a.id, inv, from.Subject, from.Body)
		edited = plan(ctx, a.id, inv, from.Subject, "Please pay, as agreed on the phone.")
		claimed = plan(ctx, a.id, inv, from.Subject, from.Body)
		otherInvoice = plan(ctx, a.id, other, from.Subject, from.Body)
		sent = plan(ctx, a.id, inv, from.Subject, from.Body)
		_, err := repo.Claim(ctx, inv, claimed.ID, at)
		require.NoError(t, err)
		got, err := repo.Claim(ctx, inv, sent.ID, at)
		require.NoError(t, err)
		got.MarkSent(at)
		require.NoError(t, repo.Update(ctx, got))
		return nil
	})
	b.db(func(ctx context.Context) error {
		plan(ctx, b.id, invB, from.Subject, from.Body)
		return nil
	})

	a.db(func(ctx context.Context) error {
		require.NoError(t, repo.RetextWaiting(ctx, inv, from, to))
		text := func(s *invoices.Send) invoices.EmailText {
			got, err := repo.Get(ctx, s.InvoiceID, s.ID)
			require.NoError(t, err)
			return invoices.EmailText{Subject: got.Subject, Body: got.Body}
		}
		assert.Equal(t, to, text(waiting), "the planned email in the old words takes the new ones")
		assert.Equal(t, "Please pay, as agreed on the phone.", text(edited).Body, "one the shop wrote goes as written")
		assert.Equal(t, from, text(claimed), "one already being sent is left alone")
		assert.Equal(t, from, text(sent), "and one sent")
		assert.Equal(t, from, text(otherInvoice), "another invoice's emails too")
		return nil
	})
}
