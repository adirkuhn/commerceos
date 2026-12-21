//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appemailin "github.com/adirkuhn/commerceos/application/emailin"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/incoming"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	emailininfra "github.com/adirkuhn/commerceos/infrastructure/emailin"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

const mailSecret = "0123456789abcdef0123456789abcdef"

func shopAdmin(ctx context.Context) context.Context {
	return tenant.WithRole(ctx, tenant.RoleCustomerOwner)
}

// The ignore list is kept per shop: another shop neither sees nor
// changes it.
func TestIncomingMailFilters_IgnoreListPerShop(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	filters := repositories.NewIncomingMailFilterRepo(db)
	outbox := &eventrecordtest.Outbox{}
	svc := appemailin.NewService(db, repositories.NewIncomingMailboxRepo(db), emailininfra.IMAP{}, mailSecret, outbox).WithSenders(filters, filters)
	_, ctx := newTestTenant()
	ctx = shopAdmin(ctx)
	_, other := newTestTenant()
	other = shopAdmin(other)

	a, err := svc.IgnoreSender(ctx, "News <News@Shop.example>")
	require.NoError(t, err)
	again, err := svc.IgnoreSender(ctx, "news@shop.example")
	require.NoError(t, err)
	assert.Equal(t, a.ID, again.ID, "once on the list")
	_, err = svc.IgnoreSender(ctx, "@ads.example")
	require.NoError(t, err)
	_, err = svc.IgnoreSender(ctx, "not a sender")
	assert.ErrorIs(t, err, emailin.ErrInvalidSender)

	list, err := svc.IgnoredSenders(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "news@shop.example", list[0].Sender)
	assert.True(t, list[1].IsDomain())

	theirs, err := svc.IgnoredSenders(other)
	require.NoError(t, err)
	assert.Empty(t, theirs, "another shop sees none")
	assert.ErrorIs(t, svc.UnignoreSender(other, a.ID), emailin.ErrSenderNotFound, "nor removes one")
	assert.ErrorIs(t, svc.UnignoreSender(ctx, "not-an-id"), emailin.ErrSenderNotFound)

	require.NoError(t, svc.UnignoreSender(ctx, a.ID))
	list, err = svc.IgnoredSenders(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

// A known supplier is one whose email address has the sender's domain, or
// whose document came by mail from that domain before.
func TestIncomingMailFilters_KnownSupplier(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	filters := repositories.NewIncomingMailFilterRepo(db)
	docs := repositories.NewIncomingDocumentRepo(db)
	tid, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		withEmail := supplierRow(t, ctx, tid, "Paper Shop", "Billing <billing@paper.example>")
		mailedFrom := supplierRow(t, ctx, tid, "Coffee Co", "")
		e := incoming.NewEmail(tid, strings.Repeat("b", 64), "Coffee <noreply@mail.coffee.example>", "Your order", now, now)
		require.NoError(t, docs.CreateEmail(ctx, &e))
		require.NoError(t, docs.Create(ctx, &incoming.Document{TenantID: tid, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR",
			SupplierID: &mailedFrom, Email: &e, CreatedAt: now, UpdatedAt: now}))
		// A mail whose document has no supplier says nothing of its domain.
		n := incoming.NewEmail(tid, strings.Repeat("c", 64), "Alerts <no-reply@accounts.example.org>", "Security alert", now, now)
		require.NoError(t, docs.CreateEmail(ctx, &n))
		require.NoError(t, docs.Create(ctx, &incoming.Document{TenantID: tid, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR",
			Email: &n, CreatedAt: now, UpdatedAt: now}))
		_ = withEmail

		for address, want := range map[string]bool{
			"office@paper.example":            true,
			"other@mail.coffee.example":       true,
			"no-reply@accounts.example.org":   false,
			"someone@unknown.example":         false,
			"billing@paper.example.elsewhere": false,
		} {
			got, err := filters.KnownSupplier(ctx, address)
			require.NoError(t, err)
			assert.Equal(t, want, got, address)
		}
		return nil
	}))

	_, other := newTestTenant()
	require.NoError(t, tenant.WithTenant(other, db, func(ctx context.Context) error {
		got, err := filters.KnownSupplier(ctx, "office@paper.example")
		require.NoError(t, err)
		assert.False(t, got, "another shop's supplier is not known here")
		return nil
	}))
}

func supplierRow(t *testing.T, ctx context.Context, tenantID, name, email string) string {
	t.Helper()
	var id string
	tx, ok := txctx.FromContext(ctx)
	require.True(t, ok)
	require.NoError(t, tx.Raw(`INSERT INTO suppliers (tenant_id, name, email) VALUES (?, ?, ?) RETURNING id`, tenantID, name, email).Scan(&id).Error)
	return id
}

// The mailbox read end to end: a security alert without a file is
// skipped and listed, a receipt in the text and a supplier's PDF become
// drafts, an ignored sender's PDF is skipped; every mail is marked read
// and moved, so none is read again.
func TestIncomingMailFilters_Poll(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	tid, ctx := newTestTenant()
	ctx = shopAdmin(ctx)
	now := time.Now().UTC().Truncate(time.Second)
	outbox := &eventrecordtest.Outbox{}
	filters := repositories.NewIncomingMailFilterRepo(db)
	mailboxes := repositories.NewIncomingMailboxRepo(db)
	docRepo := repositories.NewIncomingDocumentRepo(db)
	settingsRepo := repositories.NewTenantSettingsRepo(db)
	docs := appincoming.NewService(db, docRepo, repositories.NewVATCodeRepo(db), settingsRepo,
		storage.NewLocalStorage(t.TempDir(), "http://files.example.com"), outbox).WithEmails(docRepo)
	enc, err := crypto.Encrypt(mailSecret, "secret")
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		return mailboxes.Save(ctx, &emailin.Mailbox{TenantID: tid, Enabled: true, Host: "imap.example.com", Port: 993, Security: emailin.SecurityTLS,
			Username: "docs@example.com", PasswordEncrypted: enc, Folder: "INBOX", ProcessedFolder: "Done", CreatedAt: now, UpdatedAt: now})
	}))
	settings := appemailin.NewService(db, mailboxes, emailininfra.IMAP{}, mailSecret, outbox).WithSenders(filters, filters)
	_, err = settings.IgnoreSender(ctx, "news@shop.example")
	require.NoError(t, err)

	box := &memBox{mails: map[uint32][]byte{
		1: mime("<1@example.com>", "Accounts <no-reply@accounts.example.org>", "Security alert", "A new sign-in on your account.", false),
		2: mime("<2@example.com>", "Shop <orders@shop.example>", "Your receipt", "Total € 12,34", false),
		3: mime("<3@example.com>", "Paper Shop <billing@paper.example>", "Hello", "See attached.", true),
		4: mime("<4@example.com>", "Shop News <news@shop.example>", "Invoice 18", "See attached.", true),
	}, done: map[uint32]string{}}
	poll := func() {
		require.NoError(t, appemailin.NewPoller(appemailin.PollDeps{
			DB: db, Mailboxes: mailboxes, Dialer: memDialer{box}, Secret: mailSecret, Parse: emailininfra.Parse, BodyPDF: emailininfra.BodyPDF,
			Documents: docs, Senders: filters, Skipped: filters, Outbox: outbox, Now: func() time.Time { return now },
		}).Run(context.Background()))
	}

	poll()

	assert.Equal(t, map[uint32]string{1: "Done", 2: "Done", 3: "Done", 4: "Done"}, box.done)
	var list []appincoming.Listed
	list, err = docs.List(ctx, incoming.Filter{}, "")
	require.NoError(t, err)
	subjects := []string{}
	for _, l := range list {
		subjects = append(subjects, l.Email.Subject)
	}
	assert.ElementsMatch(t, []string{"Your receipt", "Hello"}, subjects)

	skipped, err := settings.SkippedMails(ctx)
	require.NoError(t, err)
	require.Len(t, skipped, 2)
	reasons := map[string]emailin.SkipReason{}
	for _, s := range skipped {
		reasons[s.Subject] = s.Reason
	}
	assert.Equal(t, map[string]emailin.SkipReason{"Security alert": emailin.SkipNotABill, "Invoice 18": emailin.SkipIgnoredSender}, reasons)

	box.done = map[uint32]string{}
	poll()
	again, err := settings.SkippedMails(ctx)
	require.NoError(t, err)
	assert.Len(t, again, 2, "a mail met again is listed once")

	// Skipped mails are kept 90 days.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return filters.PruneSkipped(ctx, now.Add(time.Hour))
	}))
	gone, err := settings.SkippedMails(ctx)
	require.NoError(t, err)
	assert.Empty(t, gone)
}

// mime is a mail, with a small PDF attached when pdf is set.
func mime(id, from, subject, text string, pdf bool) []byte {
	head := fmt.Sprintf("Message-ID: %s\r\nFrom: %s\r\nTo: docs@example.com\r\nSubject: %s\r\nDate: Mon, 21 Dec 2026 10:00:00 +0000\r\nMIME-Version: 1.0\r\n", id, from, subject)
	if !pdf {
		return []byte(head + "Content-Type: text/plain; charset=utf-8\r\n\r\n" + text + "\r\n")
	}
	return []byte(head + "Content-Type: multipart/mixed; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + text + "\r\n" +
		"--b\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"" + strings.Trim(id, "<>") + ".pdf\"\r\n\r\n" +
		"%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n\r\n--b--\r\n")
}

type memBox struct {
	mails map[uint32][]byte
	done  map[uint32]string
}

func (b *memBox) Unread(_ context.Context, max int) ([]emailin.Envelope, error) {
	var out []emailin.Envelope
	for uid := uint32(1); uid <= 10 && len(out) < max; uid++ {
		if raw, ok := b.mails[uid]; ok {
			if _, read := b.done[uid]; !read {
				out = append(out, emailin.Envelope{UID: uid, Size: int64(len(raw))})
			}
		}
	}
	return out, nil
}
func (b *memBox) Fetch(_ context.Context, uid uint32) ([]byte, error) { return b.mails[uid], nil }
func (b *memBox) Done(_ context.Context, uid uint32, folder string) error {
	b.done[uid] = folder
	return nil
}
func (b *memBox) Close() error { return nil }

type memDialer struct{ box *memBox }

func (d memDialer) Dial(context.Context, emailin.Connection) (emailin.Box, error) { return d.box, nil }
