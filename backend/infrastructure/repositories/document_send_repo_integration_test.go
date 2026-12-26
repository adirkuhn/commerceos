//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestQuoteSendRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	quoteRepo, repo := repositories.NewQuoteRepo(db), repositories.NewQuoteSendRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

	qA, qB := newQuote(t, tenantA, "A", quoteLine(1, 100)), newQuote(t, tenantB, "B", quoteLine(1, 100))
	inA(func(ctx context.Context) error { return storeFinal(t, ctx, quoteRepo, qA) })
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return storeFinal(t, ctx, quoteRepo, qB) }))

	manual, err := docsend.New(qA.ID, docsend.Request{Method: docsend.Manual}, "user-1", now)
	require.NoError(t, err)
	at := now.Add(time.Hour)
	planned, err := docsend.New(qA.ID, docsend.Request{Method: docsend.Email, Recipients: []string{"a@example.com", "b.c+tag@example.com"},
		Subject: "Quote", Body: "Hello", ScheduledFor: &at}, "user-1", now.Add(time.Second))
	require.NoError(t, err)
	later := now.Add(2 * time.Hour)
	plannedB, err := docsend.New(qB.ID, docsend.Request{Method: docsend.Email, Recipients: []string{"b@example.com"}, Subject: "x", ScheduledFor: &later}, "", now)
	require.NoError(t, err)

	inA(func(ctx context.Context) error {
		manual.TenantID, planned.TenantID = tenantA, tenantA
		mustCreateDocSend(t, ctx, repo, manual)
		mustCreateDocSend(t, ctx, repo, planned)
		require.NotEmpty(t, planned.ID)

		list, err := repo.List(ctx, qA.ID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, docsend.Manual, list[0].Method)
		assert.Equal(t, qA.ID, list[0].DocumentID)
		assert.Empty(t, list[0].Recipients)
		got, err := repo.Get(ctx, qA.ID, planned.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"a@example.com", "b.c+tag@example.com"}, got.Recipients)
		assert.Equal(t, "Hello", got.Body)
		assert.True(t, got.Waiting())
		_, err = repo.Get(ctx, qA.ID, "not-an-id")
		assert.ErrorIs(t, err, docsend.ErrNotFound)

		q, err := quoteRepo.FindByID(ctx, qA.ID)
		require.NoError(t, err)
		require.NotNil(t, q.SentAt, "read with the quote")
		assert.Equal(t, now, *q.SentAt)
		summaries, _, err := quoteRepo.List(ctx, quotes.ListFilter{Limit: 50})
		require.NoError(t, err)
		require.Len(t, summaries, 1)
		require.NotNil(t, summaries[0].SentAt)
		assert.Equal(t, now, *summaries[0].SentAt)
		return nil
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		plannedB.TenantID = tenantB
		mustCreateDocSend(t, ctx, repo, plannedB)
		list, err := repo.List(ctx, qA.ID)
		require.NoError(t, err)
		assert.Empty(t, list, "another shop's sends are invisible")
		q, err := quoteRepo.FindByID(ctx, qB.ID)
		require.NoError(t, err)
		assert.Nil(t, q.SentAt, "a planned email is not sent yet")
		return nil
	}))

	var due []docsend.Due
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		list, err := repo.Due(ctx, at)
		for _, d := range list {
			if d.TenantID == tenantA || d.TenantID == tenantB {
				due = append(due, d)
			}
		}
		return err
	}))
	assert.Equal(t, []docsend.Due{{TenantID: tenantA, DocumentID: qA.ID, SendID: planned.ID}}, due, "only what is due by now")

	inA(func(ctx context.Context) error {
		claimed, err := repo.Claim(ctx, qA.ID, planned.ID, at)
		require.NoError(t, err)
		require.NotNil(t, claimed, "due, so taken")
		again, err := repo.Claim(ctx, qA.ID, planned.ID, at)
		require.NoError(t, err)
		assert.Nil(t, again, "taken once")
		planned = claimed
		planned.MarkSent(at)
		require.NoError(t, repo.Update(ctx, planned))
		got, err := repo.Get(ctx, qA.ID, planned.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"a@example.com", "b.c+tag@example.com"}, got.Recipients, "the email is kept once sent: the one record of it")
		assert.Equal(t, "Quote", got.Subject)
		assert.Equal(t, at, *got.SentAt)
		q, err := quoteRepo.FindByID(ctx, qA.ID)
		require.NoError(t, err)
		assert.Equal(t, at, *q.SentAt, "the latest send")

		missing := *planned
		missing.ID = "00000000-0000-4000-8000-000000000000"
		assert.ErrorIs(t, repo.Update(ctx, &missing), docsend.ErrNotWaiting)

		// The same action asked again gets its first send back.
		keyed, err := docsend.New(qA.ID, docsend.Request{Method: docsend.Manual, IdempotencyKey: "run-1:" + qA.ID}, "", at)
		require.NoError(t, err)
		keyed.TenantID = tenantA
		mustCreateDocSend(t, ctx, repo, keyed)
		repeat := *keyed
		repeat.ID = ""
		prev, err := repo.Create(ctx, &repeat)
		require.NoError(t, err)
		require.NotNil(t, prev)
		assert.Equal(t, keyed.ID, prev.ID)
		assert.Empty(t, repeat.ID, "nothing new kept")
		return nil
	})
	assert.Error(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO quote_sends (tenant_id, quote_id, method, recipients, sent_at) VALUES (?, ?, 'manual', '{x@example.com}', now())`,
			tenantA, qA.ID).Error
	}), "a send marked by hand keeps no addresses")
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return inTx(ctx).Exec(`INSERT INTO quote_sends (tenant_id, quote_id, method, recipients, sent_at) VALUES (?, ?, 'email', '{x@example.com}', now())`,
			tenantA, qA.ID).Error
	}), "a sent email keeps its addresses")
	assert.Error(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return db.WithContext(ctx).Exec(`INSERT INTO quote_sends (tenant_id, quote_id, method, scheduled_for) VALUES (?, ?, 'manual', now())`,
			tenantA, qA.ID).Error
	}), "marking as sent is not planned")

	inA(func(ctx context.Context) error {
		require.NoError(t, quoteRepo.Delete(ctx, qA.ID))
		list, err := repo.List(ctx, qA.ID)
		require.NoError(t, err)
		assert.Empty(t, list, "a deleted quote takes its sends along")
		return nil
	})
}

// Order confirmations keep their sends the same way, in sales_order_sends.
func TestSalesOrderSendRepo_Integration(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orderID := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	repo := repositories.NewSalesOrderSendRepo(app)
	at := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	planned, err := docsend.New(orderID, docsend.Request{Method: docsend.Email, Recipients: []string{"a@example.com"}, Subject: "Order", ScheduledFor: &at}, "", time.Now().UTC())
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error {
		planned.TenantID = tenant.IDFromContext(ctx)
		mustCreateDocSend(t, ctx, repo, planned)
		list, err := repo.List(ctx, orderID)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, orderID, list[0].DocumentID)
		assert.Equal(t, []string{"a@example.com"}, list[0].Recipients)
		require.NoError(t, planned.Cancel(time.Now().UTC()))
		require.NoError(t, repo.Update(ctx, planned))
		got, err := repo.Get(ctx, orderID, planned.ID)
		require.NoError(t, err)
		assert.NotNil(t, got.CancelledAt)
		assert.Empty(t, got.Recipients)
		return nil
	}))
}

func mustCreateDocSend(t *testing.T, ctx context.Context, repo *repositories.DocumentSendRepo, s *docsend.Send) {
	t.Helper()
	prev, err := repo.Create(ctx, s)
	require.NoError(t, err)
	require.Nil(t, prev, "a new send")
	require.NotEmpty(t, s.ID)
}
