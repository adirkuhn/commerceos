package messagecenter_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/emailin"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

type stubReceiptSettings struct {
	current mcDomain.ReadReceiptSettings
	saved   []mcDomain.ReadReceiptSettings
	err     error
}

func (s *stubReceiptSettings) Get(context.Context) (mcDomain.ReadReceiptSettings, error) {
	return s.current, s.err
}
func (s *stubReceiptSettings) Save(_ context.Context, in mcDomain.ReadReceiptSettings) error {
	s.saved = append(s.saved, in)
	return s.err
}

// senderClient is an email client that says the address it sends as.
type senderClient struct {
	stubEmailClient
	from string
	err  error
}

func (c *senderClient) SenderAddress(context.Context) (string, error) { return c.from, c.err }

func TestStamp_customerEmailsAskForAReadReceiptToTheSender(t *testing.T) {
	client := &senderClient{from: "Shop <hello@shop.example.com>"}
	stamper := appmc.NewReadReceiptStamper(newMockGormDB(t, 4), &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()})

	for _, k := range []struct {
		source     mcDomain.SentEmailSource
		toCustomer bool
	}{{mcDomain.SentEmailSourceInvoice, true}, {mcDomain.SentEmailSourceQuote, true}, {mcDomain.SentEmailSourceOrder, true}, {mcDomain.SentEmailSourceAutomation, true}} {
		msg := stamper.Stamp(tenantCtx(), client, k.source, k.toCustomer, messaging.Message{To: "anna@example.com"})
		assert.Equal(t, "hello@shop.example.com", msg.ReceiptTo, k.source)
		assert.Regexp(t, `^<[0-9a-f]{32}@shop\.example\.com>$`, msg.MessageID, k.source)
	}
}

func TestStamp_otherEmailsGetAMessageIDOnly(t *testing.T) {
	client := &senderClient{from: "hello@shop.example.com"}
	stamper := appmc.NewReadReceiptStamper(newMockGormDB(t, 0), &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()})

	for _, k := range []struct {
		source     mcDomain.SentEmailSource
		toCustomer bool
	}{{mcDomain.SentEmailSourceAutomation, false}, {mcDomain.SentEmailSourceSignInLink, true}, {mcDomain.SentEmailSourceNewsletter, true},
		{mcDomain.SentEmailSourceNotification, false}, {mcDomain.SentEmailSourceSupplierIssues, false}} {
		msg := stamper.Stamp(tenantCtx(), client, k.source, k.toCustomer, messaging.Message{To: "anna@example.com"})
		assert.Empty(t, msg.ReceiptTo, k.source)
		assert.NotEmpty(t, msg.MessageID, k.source)
	}
}

func TestStamp_switchedOffAsksNone(t *testing.T) {
	stamper := appmc.NewReadReceiptStamper(newMockGormDB(t, 1), &stubReceiptSettings{current: mcDomain.ReadReceiptSettings{Ask: false}})
	msg := stamper.Stamp(tenantCtx(), &senderClient{from: "hello@shop.example.com"}, mcDomain.SentEmailSourceInvoice, true, messaging.Message{})
	assert.Empty(t, msg.ReceiptTo)
	assert.NotEmpty(t, msg.MessageID)
}

func TestStamp_anotherReceiptAddress(t *testing.T) {
	settings := &stubReceiptSettings{current: mcDomain.ReadReceiptSettings{Ask: true, Address: "receipts@shop.example.com"}}
	stamper := appmc.NewReadReceiptStamper(newMockGormDB(t, 1), settings)
	msg := stamper.Stamp(tenantCtx(), &senderClient{from: "hello@shop.example.com"}, mcDomain.SentEmailSourceQuote, true, messaging.Message{})
	assert.Equal(t, "receipts@shop.example.com", msg.ReceiptTo)
}

func TestStamp_theDocumentsOwnSenderOnTheConnectionsDomain(t *testing.T) {
	stamper := appmc.NewReadReceiptStamper(newMockGormDB(t, 1), &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()})
	msg := stamper.Stamp(tenantCtx(), &senderClient{from: "hello@shop.example.com"}, mcDomain.SentEmailSourceInvoice, true,
		messaging.Message{FromAddress: "billing@shop.example.com"})
	assert.Equal(t, "billing@shop.example.com", msg.ReceiptTo, "the address it goes out from")
}

func TestStamp_keepsAMessageIDGiven(t *testing.T) {
	var stamper *appmc.ReadReceiptStamper
	msg := stamper.Stamp(tenantCtx(), &stubEmailClient{}, mcDomain.SentEmailSourceInvoice, true, messaging.Message{MessageID: "<given@example.com>"})
	assert.Equal(t, "<given@example.com>", msg.MessageID)
	assert.Empty(t, msg.ReceiptTo, "no settings: no receipt asked")
}

func TestStamp_settingsNotReadStillSendsWithoutAsking(t *testing.T) {
	stamper := appmc.NewReadReceiptStamper(newMockGormDB(t, 1), &stubReceiptSettings{err: errors.New("db down")})
	msg := stamper.Stamp(tenantCtx(), &senderClient{err: errors.New("no connection")}, mcDomain.SentEmailSourceInvoice, true, messaging.Message{})
	assert.Empty(t, msg.ReceiptTo)
	assert.Contains(t, msg.MessageID, "@"+messaging.FallbackMessageIDDomain+">")
}

func TestStamp_withoutATenantAsksNone(t *testing.T) {
	stamper := appmc.NewReadReceiptStamper(newMockGormDB(t, 0), &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()})
	msg := stamper.Stamp(context.Background(), &senderClient{from: "a@example.com"}, mcDomain.SentEmailSourceInvoice, true, messaging.Message{})
	assert.Empty(t, msg.ReceiptTo)
	assert.NotEmpty(t, msg.MessageID)
}

type stubReceiptRepo struct {
	sent   map[string]mcDomain.SentMessageRef
	read   map[string]mcDomain.MessageRead
	err    error
	lookup []string
}

func (r *stubReceiptRepo) FindSent(_ context.Context, id string) (*mcDomain.SentMessageRef, error) {
	r.lookup = append(r.lookup, id)
	if r.err != nil {
		return nil, r.err
	}
	s, ok := r.sent[id]
	if !ok {
		return nil, nil
	}
	return &s, nil
}
func (r *stubReceiptRepo) MarkRead(_ context.Context, m mcDomain.MessageRead) (bool, error) {
	if r.read == nil {
		r.read = map[string]mcDomain.MessageRead{}
	}
	if _, ok := r.read[m.MessageID]; ok {
		return false, nil
	}
	r.read[m.MessageID] = m
	return true, nil
}

var receiptNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func newReceiptRepo() *stubReceiptRepo {
	return &stubReceiptRepo{sent: map[string]mcDomain.SentMessageRef{
		"<a1@shop.example.com>": {ID: "send-1", Source: mcDomain.SentEmailSourceInvoice, Recipient: "anna@example.com"},
	}}
}

func displayed() mcDomain.ReadReceipt {
	return mcDomain.ReadReceipt{OriginalMessageID: " <a1@shop.example.com>", Disposition: "displayed", FinalRecipient: "Anna@example.com",
		Date: receiptNow.Add(-time.Hour)}
}

func TestRecordReadReceipt_displayedMarksTheEmailReadOnce(t *testing.T) {
	repo, outbox := newReceiptRepo(), &eventrecordtest.Outbox{}
	uc := appmc.NewRecordReadReceiptUseCase(newMockGormDB(t, 2), repo, outbox, func() time.Time { return receiptNow })

	got, err := uc.Execute(tenantCtx(), displayed())
	require.NoError(t, err)
	assert.Equal(t, mcDomain.ReceiptMarkedRead, got)
	read := repo.read["<a1@shop.example.com>"]
	assert.Equal(t, "send-1", read.Sent.ID)
	assert.Equal(t, receiptNow.Add(-time.Hour), read.At, "read when the receipt was written")
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, "messagecenter.sent_email.read", outbox.Events[0].Subject)
	assert.NotContains(t, outbox.Events[0].Payload, "recipient", "addresses stay out of events")

	again := displayed()
	again.Date = receiptNow
	got, err = uc.Execute(tenantCtx(), again)
	require.NoError(t, err)
	assert.Equal(t, mcDomain.ReceiptAlreadyRead, got)
	assert.Equal(t, receiptNow.Add(-time.Hour), repo.read["<a1@shop.example.com>"].At, "the first read stands")
	assert.Len(t, outbox.Events, 1, "a second receipt changes nothing")
}

func TestRecordReadReceipt_marksNothingOtherwise(t *testing.T) {
	deleted := displayed()
	deleted.Disposition = "deleted"
	other := displayed()
	other.FinalRecipient = "bob@example.com"
	unknown := displayed()
	unknown.OriginalMessageID = "<nope@shop.example.com>"
	none := displayed()
	none.OriginalMessageID = ""

	for name, c := range map[string]struct {
		r    mcDomain.ReadReceipt
		want mcDomain.ReceiptOutcome
		txs  int
	}{
		"deleted":         {deleted, mcDomain.ReceiptNotDisplayed, 1},
		"other recipient": {other, mcDomain.ReceiptOtherRecipient, 1},
		"unknown id":      {unknown, mcDomain.ReceiptUnknownMessage, 1},
		"no id":           {none, mcDomain.ReceiptUnknownMessage, 0},
	} {
		repo, outbox := newReceiptRepo(), &eventrecordtest.Outbox{}
		got, err := appmc.NewRecordReadReceiptUseCase(newMockGormDB(t, c.txs), repo, outbox, nil).Execute(tenantCtx(), c.r)
		require.NoError(t, err, name)
		assert.Equal(t, c.want, got, name)
		assert.Empty(t, repo.read, name)
		assert.Empty(t, outbox.Events, name)
	}
}

func TestRecordReadReceipt_aReceiptDatedAheadIsReadWhenItArrived(t *testing.T) {
	repo := newReceiptRepo()
	r := displayed()
	r.Date = receiptNow.Add(48 * time.Hour)
	_, err := appmc.NewRecordReadReceiptUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{}, func() time.Time { return receiptNow }).Execute(tenantCtx(), r)
	require.NoError(t, err)
	assert.Equal(t, receiptNow, repo.read["<a1@shop.example.com>"].At)
}

func TestRecordReadReceipt_aRepositoryErrorIsReturned(t *testing.T) {
	repo := newReceiptRepo()
	repo.err = errors.New("db down")
	_, err := appmc.NewRecordReadReceiptUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{}, nil).Execute(tenantCtx(), displayed())
	assert.Error(t, err)
}

type stubMailbox struct {
	m   *emailin.Mailbox
	err error
}

func (s stubMailbox) Get(context.Context) (*emailin.Mailbox, error) {
	if s.m == nil && s.err == nil {
		return nil, emailin.ErrNotFound
	}
	return s.m, s.err
}

func TestReadReceiptSettings_getShowsTheSenderAndEmailIn(t *testing.T) {
	repo := &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()}
	sender := &senderClient{from: "Shop <hello@shop.example.com>"}

	got, err := appmc.NewGetReadReceiptSettingsUseCase(newMockGormDB(t, 2), repo, sender, stubMailbox{}).Execute(tenantCtx())
	require.NoError(t, err)
	assert.True(t, got.Settings.Ask)
	assert.Equal(t, "hello@shop.example.com", got.SenderAddress)
	assert.False(t, got.EmailInOn, "no mailbox set up")

	got, err = appmc.NewGetReadReceiptSettingsUseCase(newMockGormDB(t, 2), repo, sender, stubMailbox{m: &emailin.Mailbox{Enabled: true}}).Execute(tenantCtx())
	require.NoError(t, err)
	assert.True(t, got.EmailInOn)

	got, err = appmc.NewGetReadReceiptSettingsUseCase(newMockGormDB(t, 2), repo, sender, stubMailbox{m: &emailin.Mailbox{Enabled: false}}).Execute(tenantCtx())
	require.NoError(t, err)
	assert.False(t, got.EmailInOn, "a mailbox switched off reads nothing")

	_, err = appmc.NewGetReadReceiptSettingsUseCase(newMockGormDB(t, 2), repo, sender, stubMailbox{err: errors.New("db down")}).Execute(tenantCtx())
	assert.Error(t, err)
}

func TestReadReceiptSettings_updateSavesAndSaysWhatChanged(t *testing.T) {
	repo, outbox := &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()}, &eventrecordtest.Outbox{}
	uc := appmc.NewUpdateReadReceiptSettingsUseCase(newMockGormDB(t, 2), repo, outbox, &senderClient{from: "hello@shop.example.com"}, stubMailbox{})

	got, err := uc.Execute(tenantCtx(), mcDomain.ReadReceiptSettings{Ask: false, Address: " receipts@shop.example.com "})
	require.NoError(t, err)
	assert.Equal(t, mcDomain.ReadReceiptSettings{TenantID: "tenant-1", Ask: false, Address: "receipts@shop.example.com"}, got.Settings)
	assert.Equal(t, "hello@shop.example.com", got.SenderAddress)
	require.Len(t, repo.saved, 1)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, "messagecenter.read_receipt_settings.updated", outbox.Events[0].Subject)
}

func TestReadReceiptSettings_unchangedRaisesNoEvent(t *testing.T) {
	repo, outbox := &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()}, &eventrecordtest.Outbox{}
	_, err := appmc.NewUpdateReadReceiptSettingsUseCase(newMockGormDB(t, 2), repo, outbox, &stubEmailClient{}, stubMailbox{}).
		Execute(tenantCtx(), mcDomain.DefaultReadReceiptSettings())
	require.NoError(t, err)
	assert.Empty(t, outbox.Events)
}

func TestReadReceiptSettings_aBadAddressIsRefused(t *testing.T) {
	repo := &stubReceiptSettings{}
	_, err := appmc.NewUpdateReadReceiptSettingsUseCase(newMockGormDB(t, 0), repo, &eventrecordtest.Outbox{}, &stubEmailClient{}, stubMailbox{}).
		Execute(tenantCtx(), mcDomain.ReadReceiptSettings{Ask: true, Address: "not an address"})
	assert.ErrorIs(t, err, mcDomain.ErrReadReceiptAddress)
	assert.Empty(t, repo.saved)
}

func TestReadReceiptSettings_aSaveErrorIsReturned(t *testing.T) {
	repo := &stubReceiptSettings{err: errors.New("db down")}
	_, err := appmc.NewUpdateReadReceiptSettingsUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{}, &stubEmailClient{}, stubMailbox{}).
		Execute(tenantCtx(), mcDomain.DefaultReadReceiptSettings())
	assert.Error(t, err)
}
