package emailin_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/incoming"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

const secret = "0123456789abcdef0123456789abcdef"

var now = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func adminCtx() context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerOwner)
}

func mockDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type memMailboxes struct {
	m      *emailin.Mailbox
	states []emailin.Mailbox
}

func (r *memMailboxes) Get(context.Context) (*emailin.Mailbox, error) {
	if r.m == nil {
		return nil, emailin.ErrNotFound
	}
	c := *r.m
	return &c, nil
}
func (r *memMailboxes) Save(_ context.Context, m *emailin.Mailbox) error {
	c := *m
	r.m = &c
	return nil
}
func (r *memMailboxes) Delete(context.Context) error {
	if r.m == nil {
		return emailin.ErrNotFound
	}
	r.m = nil
	return nil
}
func (r *memMailboxes) SaveState(_ context.Context, m emailin.Mailbox) error {
	r.states = append(r.states, m)
	if r.m != nil {
		r.m.Failures, r.m.NextAttemptAt, r.m.LastCheckedAt, r.m.LastErrorCode = m.Failures, m.NextAttemptAt, m.LastCheckedAt, m.LastErrorCode
	}
	return nil
}
func (r *memMailboxes) ListDue(_ context.Context, at time.Time) ([]emailin.Mailbox, error) {
	if r.m == nil || !r.m.Due(at) {
		return nil, nil
	}
	return []emailin.Mailbox{*r.m}, nil
}

type fakeBox struct {
	mails  map[uint32][]byte
	sizes  map[uint32]int64
	done   map[uint32]string
	closed bool
}

func newBox() *fakeBox {
	return &fakeBox{mails: map[uint32][]byte{}, sizes: map[uint32]int64{}, done: map[uint32]string{}}
}

func (b *fakeBox) add(uid uint32, raw string) {
	b.mails[uid] = []byte(raw)
	b.sizes[uid] = int64(len(raw))
}

func (b *fakeBox) Unread(_ context.Context, max int) ([]emailin.Envelope, error) {
	var out []emailin.Envelope
	for uid := uint32(1); uid <= 100 && len(out) < max; uid++ {
		if _, ok := b.mails[uid]; ok {
			if _, read := b.done[uid]; !read {
				out = append(out, emailin.Envelope{UID: uid, Size: b.sizes[uid]})
			}
		}
	}
	return out, nil
}
func (b *fakeBox) Fetch(_ context.Context, uid uint32) ([]byte, error) { return b.mails[uid], nil }
func (b *fakeBox) Done(_ context.Context, uid uint32, folder string) error {
	b.done[uid] = folder
	return nil
}
func (b *fakeBox) Close() error { b.closed = true; return nil }

type fakeDialer struct {
	box *fakeBox
	err error
	got []emailin.Connection
}

func (d *fakeDialer) Dial(_ context.Context, c emailin.Connection) (emailin.Box, error) {
	d.got = append(d.got, c)
	if d.err != nil {
		return nil, d.err
	}
	return d.box, nil
}

type addCall struct {
	mail    appincoming.EmailInput
	uploads []appincoming.Upload
}

type fakeAdder struct {
	calls []addCall
	seen  map[string]bool
	err   error
}

func (a *fakeAdder) AddFromEmail(_ context.Context, mail appincoming.EmailInput, uploads []appincoming.Upload) ([]incoming.Document, error) {
	if a.err != nil {
		return nil, a.err
	}
	if a.seen == nil {
		a.seen = map[string]bool{}
	}
	if a.seen[mail.Key] {
		return nil, fmt.Errorf("addFromEmail: %w", incoming.ErrEmailAlreadyAdded)
	}
	a.seen[mail.Key] = true
	a.calls = append(a.calls, addCall{mail, uploads})
	return make([]incoming.Document, len(uploads)), nil
}

type fakeNotifier struct {
	got []appnotifications.CreateNotificationInput
}

func (n *fakeNotifier) Execute(_ context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	n.got = append(n.got, in)
	return &notificationsDomain.Notification{}, nil
}

// fakeParse reads a test mail: "id|subject|file names|from|text" --
// file names separated by commas, each with a PDF body; from and text are
// optional.
func fakeParse(raw []byte) (emailin.Message, error) {
	var id string
	if _, err := fmt.Sscanf(string(raw), "%s", &id); err != nil || id == "broken" {
		return emailin.Message{}, errors.New("unreadable")
	}
	parts := strings.SplitN(string(raw), "|", 5)
	for len(parts) < 5 {
		parts = append(parts, "")
	}
	from := parts[3]
	if from == "" {
		from = "Jan Voorbeeld <jan@example.com>"
	}
	m := emailin.Message{MessageID: parts[0], From: from, Subject: parts[1], Date: now, Text: parts[4]}
	for _, f := range strings.Split(parts[2], ",") {
		if f == "" {
			continue
		}
		data := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")
		if f == "page.html" {
			data = []byte("<html><body>x</body></html>")
		}
		m.Files = append(m.Files, emailin.File{Name: f, ContentType: "application/pdf", Data: data})
	}
	return m, nil
}

type fakeSenders struct {
	ignored []emailin.IgnoredSender
	known   map[string]bool
	asked   []string
}

func (f *fakeSenders) ListIgnored(context.Context) ([]emailin.IgnoredSender, error) {
	return f.ignored, nil
}
func (f *fakeSenders) AddIgnored(_ context.Context, s *emailin.IgnoredSender) error {
	for _, e := range f.ignored {
		if e.Sender == s.Sender {
			*s = e
			return nil
		}
	}
	s.ID = fmt.Sprintf("s%d", len(f.ignored)+1)
	f.ignored = append(f.ignored, *s)
	return nil
}
func (f *fakeSenders) DeleteIgnored(_ context.Context, id string) error {
	for i, e := range f.ignored {
		if e.ID == id {
			f.ignored = append(f.ignored[:i], f.ignored[i+1:]...)
			return nil
		}
	}
	return emailin.ErrSenderNotFound
}
func (f *fakeSenders) KnownSupplier(_ context.Context, address string) (bool, error) {
	f.asked = append(f.asked, address)
	return f.known[emailin.DomainOf(address)], nil
}

type fakeSkipped struct {
	got    []emailin.Skipped
	pruned []time.Time
}

func (f *fakeSkipped) RecordSkipped(_ context.Context, s emailin.Skipped) error {
	f.got = append(f.got, s)
	return nil
}
func (f *fakeSkipped) ListSkipped(_ context.Context, limit int) ([]emailin.Skipped, error) {
	if len(f.got) > limit {
		return f.got[:limit], nil
	}
	return f.got, nil
}
func (f *fakeSkipped) PruneSkipped(_ context.Context, before time.Time) error {
	f.pruned = append(f.pruned, before)
	return nil
}

func fakeBodyPDF(m emailin.Message) ([]byte, error) {
	return []byte("%PDF-1.4\n% body of " + m.Subject + "\n"), nil
}

// fakeReceipt reads a test read receipt: "MDN <original id> <disposition>
// <final recipient>"; "MDN broken" is one that cannot be read. Any other
// mail is no receipt.
func fakeReceipt(raw []byte) (mcDomain.ReadReceipt, bool, error) {
	f := strings.Fields(string(raw))
	if len(f) == 0 || f[0] != "MDN" {
		return mcDomain.ReadReceipt{}, false, nil
	}
	if len(f) != 4 {
		return mcDomain.ReadReceipt{}, true, fmt.Errorf("%w: read receipt", emailin.ErrMailUnreadable)
	}
	return mcDomain.ReadReceipt{OriginalMessageID: f[1], Disposition: f[2], FinalRecipient: f[3]}, true, nil
}

// fakeReceipts knows one email the shop sent, <sent@shop.example.com> to
// anna@example.com, and marks it read once.
type fakeReceipts struct {
	got  []mcDomain.ReadReceipt
	read int
	err  error
}

func (f *fakeReceipts) Execute(_ context.Context, r mcDomain.ReadReceipt) (mcDomain.ReceiptOutcome, error) {
	f.got = append(f.got, r)
	switch {
	case f.err != nil:
		return "", f.err
	case r.OriginalMessageID != "<sent@shop.example.com>":
		return mcDomain.ReceiptUnknownMessage, nil
	case !r.IsFrom("anna@example.com"):
		return mcDomain.ReceiptOtherRecipient, nil
	case !r.Displayed():
		return mcDomain.ReceiptNotDisplayed, nil
	case f.read > 0:
		return mcDomain.ReceiptAlreadyRead, nil
	}
	f.read++
	return mcDomain.ReceiptMarkedRead, nil
}
