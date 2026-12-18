//go:build integration

package repositories_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/docsend"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func signaturePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 60, 20))
	for x := 5; x < 55; x++ {
		img.Set(x, 10, color.Black)
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

// Runs as commerceos_app so RLS applies, like production.
func TestQuoteOnlineRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	quoteRepo, repo := repositories.NewQuoteRepo(db), repositories.NewQuoteOnlineRepo(db)
	tenantA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }
	now := time.Now().UTC().Truncate(time.Microsecond)

	q := newQuote(t, tenantA, "A", quoteLine(1, 100))
	inA(func(ctx context.Context) error { return storeFinal(t, ctx, quoteRepo, q) })

	var token string
	inA(func(ctx context.Context) error {
		o, err := repo.Online(ctx, q.ID)
		require.NoError(t, err)
		assert.Equal(t, q.ID, o.QuoteID)
		assert.Nil(t, o.TokenHash, "none yet")

		o.TenantID = tenantA
		token, err = o.NewLink(now, 30)
		require.NoError(t, err)
		require.NoError(t, o.SignAsShop(quotes.Signature{Name: "Example Shop B.V.", Image: signaturePNG(t), SignedAt: now, SignedBy: "user-1"}))
		require.NoError(t, repo.SaveOnline(ctx, o))

		got, err := quoteRepo.FindByID(ctx, q.ID)
		require.NoError(t, err)
		require.NotNil(t, got.LinkExpiresAt)
		assert.Equal(t, now.Add(30*24*time.Hour), *got.LinkExpiresAt)
		assert.Equal(t, quotes.StatusFinal, got.Status(now))
		return nil
	})

	// The public page finds it by its link alone, across shops.
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		o, err := repo.ByTokenHash(ctx, quotes.HashToken(token))
		require.NoError(t, err)
		assert.Equal(t, tenantA, o.TenantID)
		assert.True(t, o.Opens(token, now))
		require.NotNil(t, o.Shop)
		assert.Equal(t, "user-1", o.Shop.SignedBy)
		_, err = repo.ByTokenHash(ctx, quotes.HashToken("nope"))
		assert.ErrorIs(t, err, quotes.ErrLinkNotFound)
		return nil
	}))
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		_, err := repo.ByTokenHash(ctx, quotes.HashToken(token))
		assert.ErrorIs(t, err, quotes.ErrLinkNotFound, "another shop sees nothing")
		return nil
	}))

	inA(func(ctx context.Context) error {
		o, err := repo.Online(ctx, q.ID)
		require.NoError(t, err)
		require.NoError(t, o.Accept(quotes.Signature{Name: "Jan Voorbeeld", Email: "jan@example.com", Image: signaturePNG(t),
			IP: "192.0.2.1", UserAgent: "test", SignedAt: now.Add(time.Minute)}))
		require.NoError(t, repo.SaveOnline(ctx, o))

		got, err := repo.Online(ctx, q.ID)
		require.NoError(t, err)
		assert.Equal(t, quotes.Accepted, got.Answer)
		require.NotNil(t, got.Customer)
		assert.Equal(t, "jan@example.com", got.Customer.Email)
		assert.Equal(t, "192.0.2.1", got.Customer.IP)
		assert.Len(t, got.Signatures(), 2)

		summaries, _, err := quoteRepo.List(ctx, quotes.ListFilter{Limit: 10})
		require.NoError(t, err)
		require.Len(t, summaries, 1)
		assert.Equal(t, quotes.StatusAccepted, summaries[0].Status(now))
		return nil
	})
}

func TestQuoteRepo_Integration_listByStatus(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	quoteRepo, online, sends := repositories.NewQuoteRepo(db), repositories.NewQuoteOnlineRepo(db), repositories.NewQuoteSendRepo(db)
	tenantA, ctxA := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	yesterday := now.AddDate(0, 0, -1)

	ids := map[quotes.Status]string{}
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		draft := newQuote(t, tenantA, "draft", quoteLine(1, 100))
		require.NoError(t, quoteRepo.Create(ctx, draft))
		ids[quotes.StatusDraft] = draft.ID
		final := newQuote(t, tenantA, "final", quoteLine(1, 100))
		require.NoError(t, storeFinal(t, ctx, quoteRepo, final))
		ids[quotes.StatusFinal] = final.ID

		sent := newQuote(t, tenantA, "sent", quoteLine(1, 100))
		require.NoError(t, storeFinal(t, ctx, quoteRepo, sent))
		snd, err := docsend.New(sent.ID, docsend.Request{Method: docsend.Email, Recipients: []string{"a@example.com"}, Subject: "x", Online: true}, "", now)
		require.NoError(t, err)
		snd.TenantID = tenantA
		snd.MarkSent(now) // its email went
		mustCreateDocSend(t, ctx, sends, snd)
		ids[quotes.StatusSent] = sent.ID

		expired := newQuote(t, tenantA, "expired", quoteLine(1, 100))
		expired.QuoteDate = yesterday.AddDate(0, 0, -5)
		expired.ValidUntil = &yesterday
		require.NoError(t, storeFinal(t, ctx, quoteRepo, expired))
		ids[quotes.StatusExpired] = expired.ID

		for _, a := range []quotes.Answer{quotes.Accepted, quotes.Rejected} {
			q := newQuote(t, tenantA, string(a), quoteLine(1, 100))
			require.NoError(t, storeFinal(t, ctx, quoteRepo, q))
			o := &quotes.Online{QuoteID: q.ID, TenantID: tenantA}
			if a == quotes.Accepted {
				require.NoError(t, o.Accept(quotes.Signature{Name: "Jan Voorbeeld", Email: "jan@example.com", Image: signaturePNG(t), SignedAt: now}))
			} else {
				require.NoError(t, o.Reject("no", now))
			}
			require.NoError(t, online.SaveOnline(ctx, o))
			ids[quotes.Status(a)] = q.ID
		}

		list, err := sends.List(ctx, sent.ID)
		require.NoError(t, err)
		assert.True(t, list[0].Online, "kept with the send")

		for _, st := range quotes.Statuses {
			st := st
			got, total, err := quoteRepo.List(ctx, quotes.ListFilter{Status: &st, Now: now, Limit: 50})
			require.NoError(t, err)
			require.Len(t, got, 1, st)
			assert.EqualValues(t, 1, total)
			assert.Equal(t, ids[st], got[0].ID, st)
			assert.Equal(t, st, got[0].Status(now))
		}
		return nil
	}))
}

func TestWorkflowRepo_Integration_quoteSettings(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewWorkflowRepo(db)
	tenantA, ctxA := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)

	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		wh := &invDomain.Warehouse{TenantID: tenantA, Name: "Main", Active: true, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repositories.NewWarehouseRepo(db).Create(ctx, wh))
		w, err := workflows.New(tenantA, workflows.Input{Name: "Quotes",
			Quotes:             &workflows.QuoteSettings{Signing: true, LinkDays: 10, ShopSignsFirst: true, AutoOrder: true, OrderWarehouseID: &wh.ID},
			QuoteEmailSubjects: map[string]string{"nl": "Offerte {quote_number}"},
			QuoteEmailBodies:   map[string]string{"en": "Answer at {link}"},
		}, now)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, w))

		got, err := repo.Get(ctx, w.ID)
		require.NoError(t, err)
		assert.Equal(t, w.Quotes, got.Quotes)
		assert.Equal(t, map[string]string{"nl": "Offerte {quote_number}"}, got.QuoteEmailSubjects)
		assert.Equal(t, map[string]string{"en": "Answer at {link}"}, got.QuoteEmailBodies)

		require.NoError(t, w.Revise(workflows.Input{Name: "Quotes"}, now))
		require.NoError(t, repo.Update(ctx, w))
		got, err = repo.Get(ctx, w.ID)
		require.NoError(t, err)
		assert.Equal(t, workflows.StandardQuoteSettings, got.Quotes)
		assert.Empty(t, got.QuoteEmailBodies)
		return nil
	}))
}
