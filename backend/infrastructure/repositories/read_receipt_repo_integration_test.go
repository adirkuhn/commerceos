//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/invoices"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production: a receipt finds
// the email it is about by Message-ID in the saved messages and in the
// documents' sends of the shop alone, is kept once, and the Sent list
// shows who read what.
func TestReadReceiptRepo_Integration(t *testing.T) {
	t.Parallel()
	super, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	run := func(ctx context.Context, fn func(ctx context.Context) error) error { return tenant.WithTenant(ctx, db, fn) }
	repo, sent := repositories.NewReadReceiptRepo(db), repositories.NewSentEmailRepo(db)
	invRepo, vatRepo, invoiceSends := repositories.NewInvoiceRepo(db), repositories.NewVATCodeRepo(db), repositories.NewInvoiceSendRepo(db)
	orderSends := repositories.NewSalesOrderSendRepo(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	shop, other := newReminderShop(t, run), newReminderShop(t, run)

	// A saved automation email to the customer.
	automation := mcDomain.SentEmail{TenantID: shop.id, Source: mcDomain.SentEmailSourceAutomation, Recipient: "ana@example.com", Subject: "Shipped",
		Status: mcDomain.SentEmailSent, MessageID: "<m1@shop.example.com>", CreatedAt: now.Add(-time.Hour)}
	shop.db(func(ctx context.Context) error { return sent.Create(ctx, &automation) })

	// An invoice emailed to two addresses, one email each.
	invID := shop.invoice(invRepo, vatRepo, "A-1", now.AddDate(0, 0, 14), nil)
	invSend, err := invoices.NewSend(invID, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"ana@example.com", "bo@example.com"},
		Subject: "Invoice A-1"}, "user-1", now.Add(-2*time.Hour))
	require.NoError(t, err)
	shop.db(func(ctx context.Context) error {
		invSend.TenantID = shop.id
		mustCreateSend(t, ctx, invoiceSends, invSend)
		invSend.MessageIDs = []string{"<i1@shop.example.com>", "<i2@shop.example.com>"}
		invSend.MarkSent(now.Add(-2 * time.Hour))
		return invoiceSends.Update(ctx, invSend)
	})

	// An order confirmation.
	_, warehouseID := seedProductSKUWarehouse(t, super, shop.ctx)
	orderID := seedSalesOrderForPickingDB(t, super, shop.ctx, warehouseID)
	orderSend, err := docsend.New(orderID, docsend.Request{Method: docsend.Email, Recipients: []string{"ana@example.com"}, Subject: "Order"},
		"user-1", now.Add(-3*time.Hour))
	require.NoError(t, err)
	shop.db(func(ctx context.Context) error {
		orderSend.TenantID = shop.id
		mustCreateDocSend(t, ctx, orderSends, orderSend)
		orderSend.MessageIDs = []string{"<o1@shop.example.com>"}
		orderSend.MarkSent(now.Add(-3 * time.Hour))
		require.NoError(t, orderSends.Update(ctx, orderSend))
		got, err := orderSends.Get(ctx, orderID, orderSend.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"<o1@shop.example.com>"}, got.MessageIDs, "kept with the send")
		return nil
	})

	find := func(sh reminderShop, id string) *mcDomain.SentMessageRef {
		var out *mcDomain.SentMessageRef
		sh.db(func(ctx context.Context) error {
			var err error
			out, err = repo.FindSent(ctx, id)
			return err
		})
		return out
	}
	assert.Equal(t, &mcDomain.SentMessageRef{ID: automation.ID, Source: mcDomain.SentEmailSourceAutomation, Recipient: "ana@example.com"},
		find(shop, "<m1@shop.example.com>"))
	assert.Equal(t, &mcDomain.SentMessageRef{ID: invSend.ID, Source: mcDomain.SentEmailSourceInvoice, Recipient: "bo@example.com"},
		find(shop, "<i2@shop.example.com>"), "the address that email went to")
	assert.Equal(t, &mcDomain.SentMessageRef{ID: orderSend.ID, Source: mcDomain.SentEmailSourceOrder, Recipient: "ana@example.com"},
		find(shop, "<o1@shop.example.com>"))
	assert.Nil(t, find(shop, "<unknown@shop.example.com>"))
	assert.Nil(t, find(other, "<m1@shop.example.com>"), "another shop never finds this shop's emails")
	assert.Nil(t, find(other, "<i1@shop.example.com>"))

	mark := func(sh reminderShop, r mcDomain.MessageRead) bool {
		var out bool
		sh.db(func(ctx context.Context) error {
			var err error
			out, err = repo.MarkRead(ctx, r)
			return err
		})
		return out
	}
	readBo := mcDomain.MessageRead{MessageID: "<i2@shop.example.com>", Sent: *find(shop, "<i2@shop.example.com>"), At: now.Add(-time.Minute)}
	assert.True(t, mark(shop, readBo))
	again := readBo
	again.At = now
	assert.False(t, mark(shop, again), "a second receipt changes nothing")
	assert.True(t, mark(shop, mcDomain.MessageRead{MessageID: "<m1@shop.example.com>", Sent: *find(shop, "<m1@shop.example.com>"), At: now}))
	// Another shop may hold the same Message-ID; its read is its own.
	assert.True(t, mark(other, mcDomain.MessageRead{MessageID: "<i2@shop.example.com>",
		Sent: mcDomain.SentMessageRef{ID: invSend.ID, Source: mcDomain.SentEmailSourceInvoice, Recipient: "x@example.com"}, At: now}))

	list := func(sh reminderShop) map[string]mcDomain.SentEmail {
		out := map[string]mcDomain.SentEmail{}
		sh.db(func(ctx context.Context) error {
			items, _, err := sent.List(ctx, mcDomain.SentEmailFilter{})
			for _, e := range items {
				out[e.ID] = e
			}
			return err
		})
		return out
	}
	got := list(shop)
	assert.Equal(t, []mcDomain.SentEmailRead{{Recipient: "bo@example.com", At: now.Add(-time.Minute)}}, got[invSend.ID].Reads,
		"only the recipient the receipt is from, the first read")
	assert.Equal(t, []mcDomain.SentEmailRead{{Recipient: "ana@example.com", At: now}}, got[automation.ID].Reads)
	assert.Empty(t, got[orderSend.ID].Reads, "no receipt: just sent")
	shop.db(func(ctx context.Context) error {
		found, err := sent.FindByID(ctx, invSend.ID)
		require.NoError(t, err)
		assert.Len(t, found.Reads, 1, "the message read with its reads")
		return nil
	})

	var visible int
	other.db(func(ctx context.Context) error {
		return inTx(ctx).Raw(`SELECT count(*) FROM sent_message_reads`).Scan(&visible).Error
	})
	assert.Equal(t, 1, visible, "RLS: a shop sees its own receipts only")

	// A deleted message takes its reads with it.
	shop.db(func(ctx context.Context) error {
		_, err := sent.Delete(ctx, []string{automation.ID})
		require.NoError(t, err)
		var left int
		require.NoError(t, inTx(ctx).Raw(`SELECT count(*) FROM sent_message_reads WHERE sent_id = ?`, automation.ID).Scan(&left).Error)
		assert.Zero(t, left)
		return nil
	})
}

func TestReadReceiptSettingsRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewReadReceiptSettingsRepo(db)
	shopA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	in := func(ctx context.Context, fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctx, db, fn)) }

	in(ctxA, func(ctx context.Context) error {
		got, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.True(t, got.Ask, "asked by default")
		assert.Empty(t, got.Address)
		require.NoError(t, repo.Save(ctx, mcDomain.ReadReceiptSettings{TenantID: shopA, Ask: false, Address: "receipts@example.com"}))
		got, err = repo.Get(ctx)
		require.NoError(t, err)
		assert.Equal(t, mcDomain.ReadReceiptSettings{TenantID: shopA, Ask: false, Address: "receipts@example.com"}, got)
		require.NoError(t, repo.Save(ctx, mcDomain.ReadReceiptSettings{TenantID: shopA, Ask: true}))
		got, err = repo.Get(ctx)
		require.NoError(t, err)
		assert.Empty(t, got.Address, "back to the sender's address")
		return nil
	})
	in(ctxB, func(ctx context.Context) error {
		got, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.True(t, got.Ask, "another shop's setting is not this one's")
		return nil
	})
}
