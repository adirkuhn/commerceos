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
	}
}

func (p *pollSetup) run(t *testing.T) {
	t.Helper()
	require.NoError(t, appemailin.NewPoller(appemailin.PollDeps{
		DB: mockDB(t, 4), Mailboxes: p.repo, Dialer: p.dialer, Secret: secret, Parse: fakeParse, BodyPDF: fakeBodyPDF,
		Documents: p.adder, Notifier: p.notifier, Outbox: p.outbox, Now: func() time.Time { return now },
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
