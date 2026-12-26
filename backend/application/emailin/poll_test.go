package emailin_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appemailin "github.com/adirkuhn/commerceos/application/emailin"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/emailin"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

type pollSetup struct {
	repo     *memMailboxes
	box      *fakeBox
	dialer   *fakeDialer
	adder    *fakeAdder
	notifier *fakeNotifier
	outbox   *eventrecordtest.Outbox
	senders  *fakeSenders
	skipped  *fakeSkipped
	receipts *fakeReceipts
}

func newPoll(t *testing.T) *pollSetup {
	t.Helper()
	enc, err := crypto.Encrypt(secret, "secret")
	require.NoError(t, err)
	box := newBox()
	return &pollSetup{
		repo: &memMailboxes{m: &emailin.Mailbox{TenantID: tenantID, Enabled: true, Host: "imap.example.com", Port: 993,
			Security: emailin.SecurityTLS, Username: "docs@example.com", PasswordEncrypted: enc, Folder: "INBOX", ProcessedFolder: "Done"}},
		box: box, dialer: &fakeDialer{box: box}, adder: &fakeAdder{}, notifier: &fakeNotifier{}, outbox: &eventrecordtest.Outbox{},
		senders: &fakeSenders{}, skipped: &fakeSkipped{}, receipts: &fakeReceipts{},
	}
}

func (p *pollSetup) run(t *testing.T) {
	t.Helper()
	require.NoError(t, appemailin.NewPoller(appemailin.PollDeps{
		DB: mockDB(t, 30), Mailboxes: p.repo, Dialer: p.dialer, Secret: secret, Parse: fakeParse, BodyPDF: fakeBodyPDF,
		Documents: p.adder, Senders: p.senders, Skipped: p.skipped, Notifier: p.notifier, Outbox: p.outbox, Now: func() time.Time { return now },
		ParseReceipt: fakeReceipt, Receipts: p.receipts,
	}).Run(context.Background()))
}

func TestPoll_AddsEachMailsDocumentsAndMovesIt(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "<a@example.com>|Invoice 17|invoice-17.pdf,page.html,terms.pdf")
	p.box.add(2, "<b@example.com>|Receipt coffee|")

	p.run(t)

	require.Len(t, p.adder.calls, 2)
	first := p.adder.calls[0]
	assert.Equal(t, "Invoice 17", first.mail.Subject)
	assert.Equal(t, emailin.Key("<a@example.com>", nil), first.mail.Key)
	require.Len(t, first.uploads, 2, "the HTML page is no document")
	assert.Equal(t, "invoice-17.pdf", first.uploads[0].Name)
	second := p.adder.calls[1]
	require.Len(t, second.uploads, 1)
	assert.Equal(t, "email.pdf", second.uploads[0].Name, "a mail without documents is printed")
	assert.Contains(t, string(second.uploads[0].Data), "Receipt coffee")

	assert.Equal(t, map[uint32]string{1: "Done", 2: "Done"}, p.box.done)
	assert.True(t, p.box.closed)
	assert.Equal(t, "secret", p.dialer.got[0].Password)
	require.Len(t, p.repo.states, 1)
	assert.Zero(t, p.repo.states[0].Failures)
	assert.Equal(t, now, *p.repo.states[0].LastCheckedAt)
	assert.Empty(t, p.notifier.got)

	e, err := p.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "incoming.mailbox.checked", e.Subject)
	assert.Equal(t, float64(2), e.Data()["mails"])
	assert.Equal(t, float64(3), e.Data()["documents"])
	assert.Equal(t, float64(0), e.Data()["skipped"])
	assert.NotContains(t, fmt.Sprint(e.Payload), "Invoice 17")
	assert.NotContains(t, fmt.Sprint(e.Payload), "example.com")
}

func TestPoll_AMailAddedBeforeIsOnlyMovedAgain(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "<a@example.com>|Invoice 17|a.pdf")
	p.adder.seen = map[string]bool{emailin.Key("<a@example.com>", nil): true}

	p.run(t)

	assert.Empty(t, p.adder.calls)
	assert.Equal(t, "Done", p.box.done[1])
}

func TestPoll_AnUnreadableMailIsSkippedNotRetried(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "broken")
	p.box.add(2, "<b@example.com>|Bill|b.pdf")

	p.run(t)

	assert.Len(t, p.adder.calls, 1)
	assert.Len(t, p.box.done, 2)
}

func TestPoll_TooLargeMailStaysUnread(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "<a@example.com>|Big|a.pdf")
	p.box.sizes[1] = 41 << 20

	p.run(t)

	assert.Empty(t, p.adder.calls)
	assert.Empty(t, p.box.done)
}

func TestPoll_FailingToAddLeavesTheMailAndBacksOff(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "<a@example.com>|Invoice 17|a.pdf")
	p.adder.err = errors.New("database down")

	p.run(t)

	assert.Empty(t, p.box.done, "tried again later")
	require.Len(t, p.repo.states, 1)
	st := p.repo.states[0]
	assert.Equal(t, 1, st.Failures)
	assert.Equal(t, "EMAIL_IN_FAILED", st.LastErrorCode)
	assert.Equal(t, now.Add(5*time.Minute), *st.NextAttemptAt)
	require.Len(t, p.notifier.got, 1)
	assert.Equal(t, notificationsDomain.TypeIncomingEmailFailing, p.notifier.got[0].Type)

	p.run(t)
	assert.Len(t, p.repo.states, 1, "not due again before the wait")
}

func TestPoll_LoginFailureIsToldOnce(t *testing.T) {
	p := newPoll(t)
	p.dialer.err = fmt.Errorf("%w: no", emailin.ErrLoginFailed)

	p.run(t)
	p.repo.m.NextAttemptAt = nil
	p.run(t)

	require.Len(t, p.repo.states, 2)
	assert.Equal(t, "EMAIL_IN_LOGIN_FAILED", p.repo.states[1].LastErrorCode)
	assert.Equal(t, 2, p.repo.states[1].Failures)
	assert.Len(t, p.notifier.got, 1)
}

func TestPoll_AnUnusablePasswordFails(t *testing.T) {
	p := newPoll(t)
	p.repo.m.PasswordEncrypted = "garbage"

	p.run(t)

	assert.Empty(t, p.dialer.got)
	assert.Equal(t, "EMAIL_IN_PASSWORD_UNUSABLE", p.repo.states[0].LastErrorCode)
}

func TestPoll_OffMailboxesAreLeftAlone(t *testing.T) {
	p := newPoll(t)
	p.repo.m.Enabled = false
	p.run(t)
	assert.Empty(t, p.dialer.got)
}

func TestPoll_AMailThatIsNoBillIsSkippedAndMoved(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "<a@example.com>|Security alert||Accounts <no-reply@accounts.example.org>|A new sign-in on your account. If this was you, you need not do anything.")

	p.run(t)

	assert.Empty(t, p.adder.calls, "no document")
	assert.Equal(t, map[uint32]string{1: "Done"}, p.box.done, "marked read and moved, so never read again")
	require.Len(t, p.skipped.got, 1)
	s := p.skipped.got[0]
	assert.Equal(t, emailin.SkipNotABill, s.Reason)
	assert.Equal(t, "Security alert", s.Subject)
	assert.Equal(t, "Accounts <no-reply@accounts.example.org>", s.From)
	assert.Equal(t, emailin.Key("<a@example.com>", nil), s.Key)
	assert.Equal(t, []string{"no-reply@accounts.example.org"}, p.senders.asked, "a known supplier would have been added")

	e, err := p.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, float64(1), e.Data()["mails"])
	assert.Equal(t, float64(1), e.Data()["skipped"])
	assert.Equal(t, []time.Time{now.Add(-emailin.SkippedKeptFor)}, p.skipped.pruned, "old skipped mails are forgotten")
}

func TestPoll_AReceiptInTheTextIsPrinted(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "<a@example.com>|Your receipt||Shop <orders@shop.example>|Total € 12,34")

	p.run(t)

	require.Len(t, p.adder.calls, 1)
	assert.Equal(t, "email.pdf", p.adder.calls[0].uploads[0].Name)
	assert.Empty(t, p.skipped.got)
	assert.Empty(t, p.senders.asked, "a bill needs no supplier")
}

func TestPoll_AKnownSuppliersMailIsPrinted(t *testing.T) {
	p := newPoll(t)
	p.senders.known = map[string]bool{"supplier.example": true}
	p.box.add(1, "<a@example.com>|December||Supplier <office@supplier.example>|See you next month")

	p.run(t)

	require.Len(t, p.adder.calls, 1)
	assert.Equal(t, "email.pdf", p.adder.calls[0].uploads[0].Name)
	assert.Empty(t, p.skipped.got)
}

func TestPoll_AMailWithADocumentIsAddedWhateverItsSubject(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "<a@example.com>|Hello there|scan.pdf|Someone <someone@unknown.example>|")

	p.run(t)

	require.Len(t, p.adder.calls, 1)
	assert.Equal(t, "scan.pdf", p.adder.calls[0].uploads[0].Name)
	assert.Empty(t, p.senders.asked)
}

func TestPoll_AnIgnoredSendersMailIsSkippedEvenWithADocument(t *testing.T) {
	p := newPoll(t)
	p.senders.ignored = []emailin.IgnoredSender{{ID: "s1", Sender: "news@shop.example"}, {ID: "s2", Sender: "ads.example"}}
	p.box.add(1, "<a@example.com>|Invoice 17|a.pdf|News <News@Shop.example>|")
	p.box.add(2, "<b@example.com>|Offer|b.pdf|Ads <hello@mail.ads.example>|")
	p.box.add(3, "<c@example.com>|Invoice 18|c.pdf|Shop <billing@shop.example>|")

	p.run(t)

	require.Len(t, p.adder.calls, 1, "only the address and the domain on the list are skipped")
	assert.Equal(t, "Invoice 18", p.adder.calls[0].mail.Subject)
	require.Len(t, p.skipped.got, 2)
	assert.Equal(t, emailin.SkipIgnoredSender, p.skipped.got[0].Reason)
	assert.Len(t, p.box.done, 3)
}

func TestPoll_AReadReceiptMarksTheEmailReadAndIsNoDocument(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "MDN <sent@shop.example.com> displayed anna@example.com")
	p.box.add(2, "MDN <sent@shop.example.com> displayed anna@example.com")
	p.box.add(3, "<bill@example.com>|Invoice 17|invoice-17.pdf")

	p.run(t)

	require.Len(t, p.receipts.got, 2, "both receipts taken")
	assert.Equal(t, 1, p.receipts.read, "a second receipt changes nothing")
	require.Len(t, p.adder.calls, 1, "a receipt never becomes an incoming document; the bill still does")
	assert.Equal(t, "Invoice 17", p.adder.calls[0].mail.Subject)
	assert.Empty(t, p.skipped.got, "a receipt is not listed as a skipped mail")
	assert.Equal(t, map[uint32]string{1: "Done", 2: "Done", 3: "Done"}, p.box.done, "receipts are marked read and moved like any mail")
	e, err := p.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, float64(3), e.Data()["mails"])
	assert.Equal(t, float64(2), e.Data()["receipts"])
	assert.Equal(t, float64(1), e.Data()["documents"])
}

func TestPoll_AReceiptThatMarksNothingStillLetsTheMailboxBeRead(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "MDN <unknown@shop.example.com> displayed anna@example.com")
	p.box.add(2, "MDN <sent@shop.example.com> displayed bob@example.com")
	p.box.add(3, "MDN <sent@shop.example.com> deleted anna@example.com")
	p.box.add(4, "MDN broken")
	p.box.add(5, "<bill@example.com>|Invoice 18|invoice-18.pdf")

	p.run(t)

	assert.Zero(t, p.receipts.read, "unknown id, another recipient, deleted, unreadable: nothing read")
	assert.Len(t, p.receipts.got, 3, "the unreadable one is not even looked up")
	assert.Len(t, p.adder.calls, 1)
	assert.Len(t, p.box.done, 5)
	require.Len(t, p.repo.states, 1)
	assert.Empty(t, p.repo.states[0].LastErrorCode, "the check succeeded")
}

func TestPoll_AReceiptThatCannotBeKeptStaysUnread(t *testing.T) {
	p := newPoll(t)
	p.receipts.err = errors.New("db down")
	p.box.add(1, "MDN <sent@shop.example.com> displayed anna@example.com")
	p.box.add(2, "<bill@example.com>|Invoice 19|invoice-19.pdf")

	p.run(t)

	assert.Empty(t, p.box.done, "tried again next time")
	require.Len(t, p.repo.states, 1)
	assert.NotEmpty(t, p.repo.states[0].LastErrorCode)
}

func TestPoll_WithoutReceiptsAReceiptIsReadLikeAnyMail(t *testing.T) {
	p := newPoll(t)
	p.box.add(1, "MDN <sent@shop.example.com> displayed anna@example.com")
	require.NoError(t, appemailin.NewPoller(appemailin.PollDeps{
		DB: mockDB(t, 30), Mailboxes: p.repo, Dialer: p.dialer, Secret: secret, Parse: fakeParse, BodyPDF: fakeBodyPDF,
		Documents: p.adder, Senders: p.senders, Skipped: p.skipped, Outbox: p.outbox, Now: func() time.Time { return now },
	}).Run(context.Background()))
	assert.Empty(t, p.receipts.got)
	assert.Len(t, p.box.done, 1)
}
