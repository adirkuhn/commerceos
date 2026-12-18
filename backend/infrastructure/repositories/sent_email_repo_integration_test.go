//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

func TestSentEmailRepo_Integration_roundTripListAndDelete(t *testing.T) {
	t.Parallel()
	// The app role, not the superuser: only it is subject to RLS.
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	tenantID, ctx := newTestTenant()
	repo := repositories.NewSentEmailRepo(db)
	in := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctx, db, fn)) }
	base := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)

	ruleID := "11111111-1111-1111-1111-111111111111"
	emails := []mcDomain.SentEmail{
		{TenantID: tenantID, Source: mcDomain.SentEmailSourceAutomation, Recipient: "ana@example.com", Subject: "Order #1001 confirmed",
			HTMLBody: "<p>Hi Ana</p>", Status: mcDomain.SentEmailSent, RuleID: ruleID, TriggerSubject: "storefront.order.placed", CreatedAt: base},
		{TenantID: tenantID, Source: mcDomain.SentEmailSourceNotification, Recipient: "team@example.com", Subject: "100% stock alert",
			HTMLBody: "<p>x</p>", Status: mcDomain.SentEmailFailed, Reason: "550 mailbox unavailable", CreatedAt: base.Add(time.Hour)},
		{TenantID: tenantID, Source: mcDomain.SentEmailSourceAutomation, Subject: "Stock report", Status: mcDomain.SentEmailSkipped,
			Reason: mcDomain.SkipNoRecipient, CreatedAt: base.Add(2 * time.Hour)},
	}
	in(func(ctx context.Context) error {
		for i := range emails {
			if err := repo.Create(ctx, &emails[i]); err != nil {
				return err
			}
		}
		return nil
	})
	require.NotEmpty(t, emails[0].ID)

	list := func(f mcDomain.SentEmailFilter) ([]mcDomain.SentEmail, int) {
		var out []mcDomain.SentEmail
		var total int
		in(func(ctx context.Context) error {
			var err error
			out, total, err = repo.List(ctx, f)
			return err
		})
		return out, total
	}

	all, total := list(mcDomain.SentEmailFilter{})
	require.Equal(t, 3, total)
	assert.Equal(t, []string{emails[2].ID, emails[1].ID, emails[0].ID}, []string{all[0].ID, all[1].ID, all[2].ID}, "newest first")
	assert.Empty(t, all[2].HTMLBody, "the list leaves bodies out")
	assert.Equal(t, ruleID, all[2].RuleID)

	page, total := list(mcDomain.SentEmailFilter{Page: 2, PerPage: 2})
	assert.Equal(t, 3, total)
	require.Len(t, page, 1)

	failed, _ := list(mcDomain.SentEmailFilter{Status: mcDomain.SentEmailFailed})
	require.Len(t, failed, 1)
	assert.Equal(t, "550 mailbox unavailable", failed[0].Reason)

	byText, _ := list(mcDomain.SentEmailFilter{Query: "ANA@"})
	require.Len(t, byText, 1)
	literal, _ := list(mcDomain.SentEmailFilter{Query: "100%"})
	require.Len(t, literal, 1, "% is matched literally")

	from := base.Add(30 * time.Minute)
	to := base.Add(90 * time.Minute)
	window, _ := list(mcDomain.SentEmailFilter{From: &from, To: &to})
	require.Len(t, window, 1)
	assert.Equal(t, emails[1].ID, window[0].ID)

	var found *mcDomain.SentEmail
	in(func(ctx context.Context) error {
		var err error
		found, err = repo.FindByID(ctx, emails[0].ID)
		return err
	})
	assert.Equal(t, "<p>Hi Ana</p>", found.HTMLBody)

	_, otherCtx := newTestTenant()
	require.NoError(t, tenant.WithTenant(otherCtx, db, func(ctx context.Context) error {
		_, err := repo.FindByID(ctx, emails[0].ID)
		assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound, "another tenant can't see it")
		return nil
	}))

	var deleted []string
	in(func(ctx context.Context) error {
		var err error
		deleted, err = repo.Delete(ctx, []string{emails[0].ID, emails[1].ID})
		return err
	})
	assert.ElementsMatch(t, []string{emails[0].ID, emails[1].ID}, deleted)
	_, total = list(mcDomain.SentEmailFilter{})
	assert.Equal(t, 1, total)
}

// The Sent list reads a shop's invoice emails from the invoice's own
// sends, next to the history: not copied, not deletable from here.
func TestSentEmailRepo_Integration_listsInvoiceEmails(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, db, fn)
	}
	invRepo, vatRepo, sends, repo := repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db), repositories.NewInvoiceSendRepo(db), repositories.NewSentEmailRepo(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	shop, other := newReminderShop(t, run), newReminderShop(t, run)
	inv := shop.invoice(invRepo, vatRepo, "2026-0001", now.AddDate(0, 0, 14), nil)
	credit := shop.invoice(invRepo, vatRepo, "2026-0002", now.AddDate(0, 0, 14), nil)
	otherInv := other.invoice(invRepo, vatRepo, "2026-0001", now.AddDate(0, 0, 14), nil)
	shop.db(func(ctx context.Context) error {
		res := inTx(ctx).Exec(`UPDATE invoices SET credits_invoice_id = ? WHERE id = ?`, inv, credit)
		require.EqualValues(t, 1, res.RowsAffected)
		return res.Error
	})

	email := func(invoiceID string, to []string, scheduled *time.Time, at time.Time) *invoices.Send {
		s, err := invoices.NewSend(invoiceID, invoices.SendRequest{Method: invoices.SendEmail, Recipients: to,
			Subject: "Factuur {invoice_number}", Body: "Hallo {customer}", ScheduledFor: scheduled}, "user-1", at)
		require.NoError(t, err)
		return s
	}
	create := func(sh reminderShop, s *invoices.Send) {
		sh.db(func(ctx context.Context) error {
			s.TenantID = sh.id
			mustCreateSend(t, ctx, sends, s)
			return nil
		})
	}
	finish := func(sh reminderShop, s *invoices.Send) {
		sh.db(func(ctx context.Context) error { return sends.Update(ctx, s) })
	}

	sentAt := now.Add(-3 * time.Hour)
	sent := email(inv, []string{"billing@example.com", "jan@example.com"}, nil, sentAt)
	create(shop, sent)
	sent.AsSent("Factuur 2026-0001", "Hallo Example Supplies B.V.\n\nGraag betalen.")
	sent.MarkSent(sentAt)
	finish(shop, sent)

	failedAt := now.Add(-2 * time.Hour)
	failed := email(credit, []string{"billing@example.com"}, nil, failedAt)
	create(shop, failed)
	failed.MarkFailed(failedAt, errors.New("smtp.Client.Send: 550 mailbox unavailable"))
	finish(shop, failed)

	stuck := email(inv, []string{"stuck@example.com"}, nil, now.Add(-time.Hour))
	create(shop, stuck)
	going := email(inv, []string{"going@example.com"}, nil, now.Add(-time.Minute))
	create(shop, going)

	later := now.Add(24 * time.Hour)
	planned := email(inv, []string{"later@example.com"}, &later, now)
	create(shop, planned)

	cancelAt := now.Add(48 * time.Hour)
	cancelled := email(inv, []string{"cancelled@example.com"}, &cancelAt, now)
	create(shop, cancelled)
	require.NoError(t, cancelled.Cancel(now))
	finish(shop, cancelled)

	manual, err := invoices.NewSend(inv, invoices.SendRequest{Method: invoices.SendManual}, "user-1", now)
	require.NoError(t, err)
	create(shop, manual)

	// Sent before invoice emails were kept: whom and what are gone.
	legacyAt := now.Add(-48 * time.Hour)
	shop.db(func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, sent_at, claimed_at) VALUES (?, ?, 'email', ?, ?)`,
			shop.id, inv, legacyAt, legacyAt).Error
	})

	create(other, email(otherInv, []string{"other@example.com"}, nil, now))

	automation := mcDomain.SentEmail{TenantID: shop.id, Source: mcDomain.SentEmailSourceAutomation, Recipient: "ana@example.com",
		Subject: "Order #1001 confirmed", HTMLBody: "<p>Hi</p>", Status: mcDomain.SentEmailSent, CreatedAt: now.Add(-90 * time.Minute)}
	shop.db(func(ctx context.Context) error { return repo.Create(ctx, &automation) })

	list := func(f mcDomain.SentEmailFilter) ([]mcDomain.SentEmail, int) {
		var out []mcDomain.SentEmail
		var total int
		shop.db(func(ctx context.Context) error {
			var err error
			out, total, err = repo.List(ctx, f)
			return err
		})
		return out, total
	}
	ids := func(es []mcDomain.SentEmail) []string {
		out := make([]string, len(es))
		for i, e := range es {
			out[i] = e.ID
		}
		return out
	}

	all, total := list(mcDomain.SentEmailFilter{})
	assert.Equal(t, 7, total, "not the cancelled one, the one marked by hand, nor another shop's")
	assert.Equal(t, []string{planned.ID, going.ID, stuck.ID, automation.ID, failed.ID, sent.ID, all[6].ID}, ids(all), "newest first, both together")

	byID := map[string]mcDomain.SentEmail{}
	for _, e := range all {
		byID[e.ID] = e
	}
	got := byID[sent.ID]
	assert.Equal(t, mcDomain.SentEmailSourceInvoice, got.Source)
	assert.Equal(t, mcDomain.SentEmailSent, got.Status)
	assert.Equal(t, "billing@example.com, jan@example.com", got.Recipient)
	assert.Equal(t, "Factuur 2026-0001", got.Subject)
	assert.Equal(t, inv, got.InvoiceID)
	assert.Equal(t, "2026-0001", got.InvoiceNumber)
	assert.False(t, got.CreditNote)
	assert.Equal(t, sentAt, got.CreatedAt.UTC())
	assert.Empty(t, got.HTMLBody, "the list leaves bodies out")

	assert.Equal(t, mcDomain.SentEmailFailed, byID[failed.ID].Status)
	assert.Equal(t, "smtp.Client.Send: 550 mailbox unavailable", byID[failed.ID].Reason, "why it failed")
	assert.Empty(t, byID[sent.ID].Reason)
	assert.True(t, byID[failed.ID].CreditNote)
	assert.Equal(t, "2026-0002", byID[failed.ID].InvoiceNumber)
	assert.Equal(t, mcDomain.SentEmailScheduled, byID[planned.ID].Status)
	assert.Equal(t, later, byID[planned.ID].CreatedAt.UTC(), "listed at its planned time")
	assert.Equal(t, mcDomain.SentEmailSending, byID[going.ID].Status)
	assert.Equal(t, mcDomain.SentEmailUnknown, byID[stuck.ID].Status, "taken long ago and never ended")
	legacy := all[6]
	assert.Equal(t, mcDomain.SentEmailSent, legacy.Status)
	assert.Empty(t, legacy.Recipient)
	assert.Equal(t, "2026-0001", legacy.InvoiceNumber)

	invoiceOnly, total := list(mcDomain.SentEmailFilter{Source: mcDomain.SentEmailSourceInvoice})
	assert.Equal(t, 6, total)
	assert.NotContains(t, ids(invoiceOnly), automation.ID)
	automationOnly, _ := list(mcDomain.SentEmailFilter{Source: mcDomain.SentEmailSourceAutomation})
	assert.Equal(t, []string{automation.ID}, ids(automationOnly), "the history's own view stays")

	scheduled, _ := list(mcDomain.SentEmailFilter{Status: mcDomain.SentEmailScheduled})
	assert.Equal(t, []string{planned.ID}, ids(scheduled))
	failedOnly, _ := list(mcDomain.SentEmailFilter{Status: mcDomain.SentEmailFailed})
	assert.Equal(t, []string{failed.ID}, ids(failedOnly))

	byRecipient, _ := list(mcDomain.SentEmailFilter{Query: "JAN@"})
	assert.Equal(t, []string{sent.ID}, ids(byRecipient), "any of its addresses")
	byNumber, _ := list(mcDomain.SentEmailFilter{Query: "2026-0002"})
	assert.Equal(t, []string{failed.ID}, ids(byNumber), "by invoice number")

	from, to := now.Add(-150*time.Minute), now.Add(-30*time.Minute)
	window, _ := list(mcDomain.SentEmailFilter{From: &from, To: &to})
	assert.Equal(t, []string{stuck.ID, automation.ID, failed.ID}, ids(window))

	page, total := list(mcDomain.SentEmailFilter{Page: 2, PerPage: 3})
	assert.Equal(t, 7, total)
	assert.Equal(t, []string{automation.ID, failed.ID, sent.ID}, ids(page))

	var found *mcDomain.SentEmail
	shop.db(func(ctx context.Context) error {
		var err error
		found, err = repo.FindByID(ctx, sent.ID)
		return err
	})
	assert.Equal(t, "<p>Hallo Example Supplies B.V.</p><p>Graag betalen.</p>", found.HTMLBody, "the message as it went out")
	assert.Equal(t, "2026-0001", found.InvoiceNumber)
	shop.db(func(ctx context.Context) error {
		_, err := repo.FindByID(ctx, cancelled.ID)
		assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound, "a cancelled email never went")
		_, err = repo.FindByID(ctx, "not-an-id")
		assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound)
		return nil
	})
	other.db(func(ctx context.Context) error {
		_, err := repo.FindByID(ctx, sent.ID)
		assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound, "another shop can't see it")
		return nil
	})

	shop.db(func(ctx context.Context) error {
		deleted, err := repo.Delete(ctx, []string{sent.ID, automation.ID})
		require.NoError(t, err)
		assert.Equal(t, []string{automation.ID}, deleted, "an invoice email stays with its invoice")
		return nil
	})
	_, total = list(mcDomain.SentEmailFilter{})
	assert.Equal(t, 6, total)
}

// inTx is the tenant transaction in ctx, for raw SQL under RLS.
func inTx(ctx context.Context) *gorm.DB {
	tx, _ := txctx.FromContext(ctx)
	return tx.WithContext(ctx)
}

// A super admin's token names its shop: the Sent list is that shop's,
// although RLS lets a super admin through. Without a shop there is no
// list to show -- not an error, and not every shop's emails.
func TestSentEmailRepo_Integration_superAdmin(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, db, fn)
	}
	invRepo, vatRepo, sends, repo := repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db), repositories.NewInvoiceSendRepo(db), repositories.NewSentEmailRepo(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	shop, other := newReminderShop(t, run), newReminderShop(t, run)
	for _, sh := range []reminderShop{shop, other} {
		inv := sh.invoice(invRepo, vatRepo, "2026-0001", now.AddDate(0, 0, 14), nil)
		s, err := invoices.NewSend(inv, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"billing@example.com"}, Subject: "Factuur"}, "user-1", now)
		require.NoError(t, err)
		sh.db(func(ctx context.Context) error {
			s.TenantID = sh.id
			mustCreateSend(t, ctx, sends, s)
			return repo.Create(ctx, &mcDomain.SentEmail{TenantID: sh.id, Source: mcDomain.SentEmailSourceAutomation, Recipient: "ana@example.com",
				Subject: "Order confirmed", Status: mcDomain.SentEmailSent, CreatedAt: now})
		})
	}
	list := func(ctx context.Context) ([]mcDomain.SentEmail, int) {
		var out []mcDomain.SentEmail
		var total int
		require.NoError(t, run(ctx, func(ctx context.Context) error {
			var err error
			out, total, err = repo.List(ctx, mcDomain.SentEmailFilter{})
			return err
		}))
		return out, total
	}

	got, total := list(tenant.WithSuperAdmin(shop.ctx))
	assert.Equal(t, 2, total, "its own shop's invoice and automation emails")
	require.Len(t, got, 2)
	for _, e := range got {
		assert.Equal(t, shop.id, e.TenantID)
	}

	none, total := list(tenant.WithSuperAdmin(context.Background()))
	assert.Zero(t, total, "no shop, no list")
	assert.Empty(t, none)
	require.NoError(t, run(tenant.WithSuperAdmin(context.Background()), func(ctx context.Context) error {
		_, err := repo.FindByID(ctx, got[0].ID)
		assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound)
		return nil
	}))
}
