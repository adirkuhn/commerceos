//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/docsend"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// journalShop is a shop with a customer, an order of theirs and a final
// quote for them.
type journalShop struct {
	id, customerID, orderID, quoteID string
	ctx                              context.Context
}

// Runs as commerceos_app so RLS applies, like production.
func TestSentMessageJournal_Integration(t *testing.T) {
	t.Parallel()
	super, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewSentEmailRepo(db)
	quoteRepo := repositories.NewQuoteRepo(db)
	quoteSends, orderSends := repositories.NewQuoteSendRepo(db), repositories.NewSalesOrderSendRepo(db)

	seed := func(customerName string) journalShop {
		id, ctx := newTestTenant()
		sh := journalShop{id: id, ctx: ctx}
		_, warehouseID := seedProductSKUWarehouse(t, super, ctx)
		sh.orderID = seedSalesOrderForPickingDB(t, super, ctx, warehouseID)
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			if err := inTx(ctx).Raw(`INSERT INTO customers (tenant_id, email, first_name, last_name) VALUES (?, 'ana@example.com', ?, 'Voorbeeld') RETURNING id`,
				id, customerName).Scan(&sh.customerID).Error; err != nil {
				return err
			}
			if err := inTx(ctx).Exec(`UPDATE sales_orders SET customer_id = ?, number = '1001' WHERE id = ?`, sh.customerID, sh.orderID).Error; err != nil {
				return err
			}
			q := newQuote(t, id, "Q", quoteLine(1, 100))
			if err := storeFinal(t, ctx, quoteRepo, q); err != nil {
				return err
			}
			sh.quoteID = q.ID
			return inTx(ctx).Exec(`UPDATE quotes SET customer_id = ? WHERE id = ?`, sh.customerID, q.ID).Error
		}))
		return sh
	}
	shop, other := seed("Ana"), seed("Bo")
	in := func(sh journalShop, fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(sh.ctx, db, fn)) }
	now := time.Now().UTC().Truncate(time.Microsecond)

	save := func(sh journalShop, e *mcDomain.SentEmail) {
		in(sh, func(ctx context.Context) error {
			e.TenantID = sh.id
			return repo.Create(ctx, e)
		})
	}
	// A WhatsApp message to the customer about their order, saved before
	// it goes and then sent.
	whatsapp := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, Channel: messaging.ChannelWhatsApp, Recipient: "31612345678",
		HTMLBody: mcDomain.TextBody("Your order shipped"), Status: mcDomain.SentEmailSending, SalesOrderID: shop.orderID,
		CustomerID: shop.customerID, DedupeKey: "automation:evt-1", SentBy: "", CreatedAt: now.Add(-time.Minute)}
	save(shop, &whatsapp)
	in(shop, func(ctx context.Context) error {
		require.NoError(t, repo.Finish(ctx, whatsapp.ID, mcDomain.SentEmailSent, "", now))
		assert.ErrorIs(t, repo.Finish(ctx, whatsapp.ID, mcDomain.SentEmailFailed, "x", now), mcDomain.ErrSentEmailNotSending, "ended once")
		return nil
	})
	// The same event again: the key finds the first one.
	again := whatsapp
	again.ID = ""
	in(shop, func(ctx context.Context) error {
		assert.ErrorIs(t, repo.Create(ctx, &again), mcDomain.ErrSentEmailDuplicate)
		return nil
	})
	// A failed one is taken again under its key, as the new attempt.
	failedFirst := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, Recipient: "team@example.com", Subject: "Try 1",
		Status: mcDomain.SentEmailSending, DedupeKey: "automation:evt-2", CreatedAt: now.Add(-time.Hour)}
	save(shop, &failedFirst)
	in(shop, func(ctx context.Context) error {
		return repo.Finish(ctx, failedFirst.ID, mcDomain.SentEmailFailed, "connection refused", now)
	})
	retry := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, Recipient: "team@example.com", Subject: "Try 2",
		Status: mcDomain.SentEmailSending, DedupeKey: "automation:evt-2", CreatedAt: now}
	save(shop, &retry)
	assert.Equal(t, failedFirst.ID, retry.ID, "the same message, tried again")
	in(shop, func(ctx context.Context) error {
		got, err := repo.FindByID(ctx, retry.ID)
		require.NoError(t, err)
		assert.Equal(t, mcDomain.SentEmailSending, got.Status)
		assert.Equal(t, "Try 2", got.Subject)
		assert.Empty(t, got.Reason)
		_, err = repo.Delete(ctx, []string{retry.ID})
		return err
	})
	// Another shop may use the same key.
	otherMsg := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, Channel: messaging.ChannelEmail, Recipient: "bo@example.com",
		Subject: "Other shop", Status: mcDomain.SentEmailSending, CustomerID: other.customerID, DedupeKey: "automation:evt-1", CreatedAt: now}
	save(other, &otherMsg)

	// Cut off while it went: unknown after a while, still sending before.
	stuck := mcDomain.SentEmail{Source: mcDomain.SentEmailSourcePaymentReminder, Channel: messaging.ChannelEmail, Recipient: "ana@example.com",
		Subject: "Reminder", Status: mcDomain.SentEmailSending, CustomerID: shop.customerID, SentBy: "user-1", CreatedAt: now.Add(-time.Hour)}
	save(shop, &stuck)
	going := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceNotification, Recipient: "team@example.com", Subject: "Low stock",
		Status: mcDomain.SentEmailSending, CreatedAt: now.Add(-2 * time.Minute)}
	save(shop, &going)
	old := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceNewsletter, Recipient: "ana@example.com", Subject: "Confirm", Status: mcDomain.SentEmailSent,
		CustomerID: shop.customerID, CreatedAt: now.AddDate(0, 0, -40)}
	save(shop, &old)

	// An order confirmation and a quote emailed, read from their sends.
	orderSend, err := docsend.New(shop.orderID, docsend.Request{Method: docsend.Email, Recipients: []string{"ana@example.com"}, Subject: "Order 1001",
		Body: "Thanks"}, "user-1", now.Add(-3*time.Hour))
	require.NoError(t, err)
	quoteSend, err := docsend.New(shop.quoteID, docsend.Request{Method: docsend.Email, Recipients: []string{"ana@example.com"}, Subject: "Your quote",
		Body: "See attached"}, "user-2", now.Add(-4*time.Hour))
	require.NoError(t, err)
	in(shop, func(ctx context.Context) error {
		orderSend.TenantID, quoteSend.TenantID = shop.id, shop.id
		mustCreateDocSend(t, ctx, orderSends, orderSend)
		orderSend.MarkSent(now.Add(-3 * time.Hour))
		require.NoError(t, orderSends.Update(ctx, orderSend))
		mustCreateDocSend(t, ctx, quoteSends, quoteSend)
		quoteSend.MarkFailed(now.Add(-4*time.Hour), assert.AnError)
		return quoteSends.Update(ctx, quoteSend)
	})

	list := func(sh journalShop, f mcDomain.SentEmailFilter) []mcDomain.SentEmail {
		var out []mcDomain.SentEmail
		in(sh, func(ctx context.Context) error {
			var err error
			out, _, err = repo.List(ctx, f)
			return err
		})
		return out
	}
	ids := func(es []mcDomain.SentEmail) []string {
		out := make([]string, len(es))
		for i, e := range es {
			out[i] = e.ID
		}
		return out
	}

	all := list(shop, mcDomain.SentEmailFilter{})
	assert.Equal(t, []string{whatsapp.ID, going.ID, stuck.ID, orderSend.ID, quoteSend.ID, old.ID}, ids(all), "every message, newest first; never another shop's")
	byID := map[string]mcDomain.SentEmail{}
	for _, e := range all {
		byID[e.ID] = e
	}
	wa := byID[whatsapp.ID]
	assert.Equal(t, messaging.ChannelWhatsApp, wa.Channel)
	assert.Equal(t, mcDomain.SentEmailSent, wa.Status)
	assert.Equal(t, shop.orderID, wa.SalesOrderID)
	assert.Equal(t, "1001", wa.OrderNumber)
	assert.Equal(t, shop.customerID, wa.CustomerID)
	assert.Equal(t, "Ana Voorbeeld", wa.CustomerName)
	assert.Equal(t, mcDomain.SentEmailUnknown, byID[stuck.ID].Status, "saved as sending long ago, never ended")
	assert.Equal(t, "user-1", byID[stuck.ID].SentBy)
	assert.Equal(t, mcDomain.SentEmailSending, byID[going.ID].Status)
	assert.Equal(t, messaging.ChannelEmail, byID[going.ID].Channel)

	o := byID[orderSend.ID]
	assert.Equal(t, mcDomain.SentEmailSourceOrder, o.Source)
	assert.Equal(t, mcDomain.SentEmailSent, o.Status)
	assert.Equal(t, "ana@example.com", o.Recipient)
	assert.Equal(t, "Order 1001", o.Subject)
	assert.Equal(t, shop.orderID, o.SalesOrderID)
	assert.Equal(t, shop.customerID, o.CustomerID, "the order's customer")
	assert.Equal(t, "user-1", o.SentBy)
	q := byID[quoteSend.ID]
	assert.Equal(t, mcDomain.SentEmailSourceQuote, q.Source)
	assert.Equal(t, mcDomain.SentEmailFailed, q.Status)
	assert.Equal(t, assert.AnError.Error(), q.Reason)
	assert.Equal(t, shop.quoteID, q.QuoteID)
	assert.Regexp(t, `^Q-\d{4}$`, q.QuoteNumber)
	assert.Equal(t, shop.customerID, q.CustomerID, "the quote's customer")

	assert.Equal(t, []string{whatsapp.ID}, ids(list(shop, mcDomain.SentEmailFilter{Channel: messaging.ChannelWhatsApp})))
	assert.Equal(t, []string{whatsapp.ID, orderSend.ID}, ids(list(shop, mcDomain.SentEmailFilter{SalesOrderID: shop.orderID})),
		"the order's messages and its confirmation")
	assert.Equal(t, []string{whatsapp.ID, stuck.ID, orderSend.ID, quoteSend.ID, old.ID}, ids(list(shop, mcDomain.SentEmailFilter{CustomerID: shop.customerID})),
		"the customer's messages and their documents' emails")
	assert.Empty(t, list(shop, mcDomain.SentEmailFilter{CustomerID: other.customerID}), "another shop's customer")
	assert.Empty(t, list(shop, mcDomain.SentEmailFilter{CustomerID: "not-a-uuid"}))
	assert.Equal(t, []string{stuck.ID}, ids(list(shop, mcDomain.SentEmailFilter{Status: mcDomain.SentEmailUnknown})))
	assert.Equal(t, []string{quoteSend.ID}, ids(list(shop, mcDomain.SentEmailFilter{Query: q.QuoteNumber})), "by quote number")
	assert.Equal(t, []string{otherMsg.ID}, ids(list(other, mcDomain.SentEmailFilter{})), "one shop never sees another's messages")

	in(shop, func(ctx context.Context) error {
		found, err := repo.FindByID(ctx, orderSend.ID)
		require.NoError(t, err)
		assert.Equal(t, "<p>Thanks</p>", found.HTMLBody, "the order email's words as they went")
		_, err = repo.FindByID(ctx, otherMsg.ID)
		assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound)

		exported, err := repo.Export(ctx, shop.customerID)
		require.NoError(t, err)
		assert.Equal(t, []string{old.ID, quoteSend.ID, orderSend.ID, stuck.ID, whatsapp.ID}, ids(exported), "oldest first")
		assert.Equal(t, mcDomain.TextBody("Your order shipped"), exported[4].HTMLBody, "with the content")
		return nil
	})

	// Purge: only the shop's saved messages older than the cutoff.
	in(shop, func(ctx context.Context) error {
		n, err := repo.DeleteBefore(ctx, now.AddDate(0, 0, -30))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		return nil
	})
	in(other, func(ctx context.Context) error {
		n, err := repo.DeleteBefore(ctx, now.Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 1, n, "its own only")
		return nil
	})
	assert.Len(t, list(shop, mcDomain.SentEmailFilter{}), 5)

	// Erasure: the customer's saved messages; their documents' emails stay.
	in(shop, func(ctx context.Context) error {
		n, err := repo.DeleteForCustomer(ctx, shop.customerID)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		return nil
	})
	assert.Equal(t, []string{orderSend.ID, quoteSend.ID}, ids(list(shop, mcDomain.SentEmailFilter{CustomerID: shop.customerID})))
	assert.Equal(t, []string{going.ID, orderSend.ID, quoteSend.ID}, ids(list(shop, mcDomain.SentEmailFilter{})), "the staff message stays")
}

func TestSentEmailSettingsRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewSentEmailSettingsRepo(db)
	shopA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	in := func(ctx context.Context, fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctx, db, fn)) }
	days := 90

	in(ctxA, func(ctx context.Context) error {
		got, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.Nil(t, got.KeepDays, "forever by default")
		require.NoError(t, repo.Save(ctx, mcDomain.SentEmailSettings{TenantID: shopA, KeepDays: &days}))
		got, err = repo.Get(ctx)
		require.NoError(t, err)
		require.NotNil(t, got.KeepDays)
		assert.Equal(t, 90, *got.KeepDays)
		return nil
	})
	in(ctxB, func(ctx context.Context) error {
		got, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.Nil(t, got.KeepDays, "another shop's setting is not this one's")
		return nil
	})
	in(tenant.WithSuperAdmin(context.Background()), func(ctx context.Context) error {
		all, err := repo.WithKeepDays(ctx)
		require.NoError(t, err)
		assert.Contains(t, all, mcDomain.SentEmailSettings{TenantID: shopA, KeepDays: &days})
		return nil
	})
	in(ctxA, func(ctx context.Context) error {
		require.NoError(t, repo.Save(ctx, mcDomain.SentEmailSettings{TenantID: shopA}))
		got, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.Nil(t, got.KeepDays, "back to forever")
		return nil
	})
	bad := 0
	assert.Error(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return repo.Save(ctx, mcDomain.SentEmailSettings{TenantID: shopA, KeepDays: &bad})
	}), "the table refuses 0 days too")
}
