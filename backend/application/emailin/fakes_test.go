package emailin_test

import (
	"context"
	"errors"
	"fmt"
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

// fakeParse reads a test mail: "id|subject|file names" -- file names
// separated by commas, each with a PDF body.
func fakeParse(raw []byte) (emailin.Message, error) {
	var id, subject, files string
	if _, err := fmt.Sscanf(string(raw), "%s", &id); err != nil || id == "broken" {
		return emailin.Message{}, errors.New("unreadable")
	}
	parts := splitN(string(raw), '|', 3)
	id, subject, files = parts[0], parts[1], parts[2]
	m := emailin.Message{MessageID: id, From: "Jan Voorbeeld <jan@example.com>", Subject: subject, Date: now}
	for _, f := range splitN(files, ',', 10) {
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

func splitN(s string, sep byte, n int) []string {
	out := []string{}
	start := 0
	for i := 0; i < len(s) && len(out) < n-1; i++ {
		if s[i] == sep {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	for len(out) < n && n <= 3 {
		out = append(out, "")
	}
	return out
}

func fakeBodyPDF(m emailin.Message) ([]byte, error) {
	return []byte("%PDF-1.4\n% body of " + m.Subject + "\n"), nil
}
