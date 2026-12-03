package emailin

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const (
	// perCheck bounds the mails read from one mailbox in one round; the
	// rest wait for the next.
	perCheck = 25
	// maxMail skips mails larger than this; they stay unread in the
	// mailbox.
	maxMail = 40 << 20
	// bodyName is the file a mail without documents is printed to.
	bodyName = "email.pdf"
)

// DocumentAdder adds a mail's files as incoming documents.
type DocumentAdder interface {
	AddFromEmail(ctx context.Context, mail appincoming.EmailInput, uploads []appincoming.Upload) ([]incoming.Document, error)
}

// Notifier tells the shop.
type Notifier interface {
	Execute(ctx context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error)
}

// PollDeps is what reading the mailboxes takes.
type PollDeps struct {
	DB        *gorm.DB
	Mailboxes emailin.Repository
	Dialer    emailin.Dialer
	Secret    string
	Parse     func(raw []byte) (emailin.Message, error)
	BodyPDF   func(m emailin.Message) ([]byte, error)
	Documents DocumentAdder
	Notifier  Notifier
	Outbox    eventrecord.Enqueuer
	Now       func() time.Time
}

// Poller reads every shop's due mailbox: each unread mail's documents
// become draft incoming documents (a mail without one is printed to a PDF
// first), then the mail is marked read and moved to the processed folder.
// A mail is added once only, by its Message-ID. When a mailbox cannot be
// read, its next check is put off, longer each time, and the shop is told
// once.
type Poller struct{ d PollDeps }

func NewPoller(d PollDeps) *Poller {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Poller{d: d}
}

// Run is the scheduler job.
func (p *Poller) Run(ctx context.Context) error {
	var due []emailin.Mailbox
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), p.d.DB, func(ctx context.Context) error {
		var err error
		due, err = p.d.Mailboxes.ListDue(ctx, p.d.Now().UTC())
		return err
	})
	if err != nil {
		return fmt.Errorf("pollMailboxes: %w", err)
	}
	for _, m := range due {
		p.check(tenant.AsTenant(ctx, m.TenantID), m)
	}
	return nil
}

type outcome struct{ mails, documents int }

func (p *Poller) check(ctx context.Context, m emailin.Mailbox) {
	res, err := p.read(ctx, m)
	now := p.d.Now().UTC()
	code := ""
	first := false
	if err != nil {
		code = codeOf(err)
		first = m.Failed(now, code)
		log.Printf("email-in %s: %v", m.TenantID, err)
	} else {
		m.Succeeded(now)
	}
	err = tenant.WithTenant(ctx, p.d.DB, func(ctx context.Context) error {
		if err := p.d.Mailboxes.SaveState(ctx, m); err != nil {
			return err
		}
		return eventrecord.Record(ctx, p.d.Outbox, events.IncomingMailboxChecked, m.TenantID, eventrecord.Data{
			"ok": code == "", "mails": res.mails, "documents": res.documents, "error_code": code})
	})
	if err != nil {
		log.Printf("email-in %s: keep the check: %v", m.TenantID, err)
	}
	if first && p.d.Notifier != nil {
		if _, err := p.d.Notifier.Execute(ctx, appnotifications.CreateNotificationInput{
			Type: notificationsDomain.TypeIncomingEmailFailing, Link: "/settings/email-in"}); err != nil {
			log.Printf("email-in %s: notify: %v", m.TenantID, err)
		}
	}
}

// read adds the mailbox's unread mail. It stops at the first mail it
// cannot add, leaving that one unread to be tried again.
func (p *Poller) read(ctx context.Context, m emailin.Mailbox) (outcome, error) {
	var res outcome
	password, err := crypto.Decrypt(p.d.Secret, m.PasswordEncrypted)
	if err != nil {
		return res, emailin.ErrPasswordUnusable
	}
	box, err := p.d.Dialer.Dial(ctx, connection(m.Host, m.Port, m.Security, m.Username, password, m.Folder))
	if err != nil {
		return res, err
	}
	defer func() { _ = box.Close() }()
	list, err := box.Unread(ctx, perCheck)
	if err != nil {
		return res, fmt.Errorf("%w: list: %v", emailin.ErrConnectFailed, err)
	}
	for _, env := range list {
		if env.Size > maxMail {
			continue
		}
		raw, err := box.Fetch(ctx, env.UID)
		if err != nil {
			return res, fmt.Errorf("%w: fetch: %v", emailin.ErrConnectFailed, err)
		}
		added, err := p.add(ctx, raw)
		if err != nil {
			return res, err
		}
		if err := box.Done(ctx, env.UID, m.ProcessedFolder); err != nil {
			return res, fmt.Errorf("%w: %v", emailin.ErrConnectFailed, err)
		}
		res.mails++
		res.documents += added
	}
	return res, nil
}

// add turns one mail into documents; a mail added before adds none. A
// mail that cannot be read is skipped (and so marked read), not retried.
func (p *Poller) add(ctx context.Context, raw []byte) (int, error) {
	msg, err := p.d.Parse(raw)
	if err != nil {
		log.Printf("email-in %s: skip an unreadable mail: %v", tenant.IDFromContext(ctx), err)
		return 0, nil
	}
	var uploads []appincoming.Upload
	for _, f := range msg.Files {
		if appincoming.Usable(f.Data) {
			uploads = append(uploads, appincoming.Upload{Name: f.Name, Data: f.Data})
		}
	}
	if len(uploads) == 0 {
		body, err := p.d.BodyPDF(msg)
		if err != nil {
			return 0, fmt.Errorf("print the mail: %w", err)
		}
		uploads = []appincoming.Upload{{Name: bodyName, Data: body}}
	}
	docs, err := p.d.Documents.AddFromEmail(ctx, appincoming.EmailInput{
		Key: emailin.Key(msg.MessageID, raw), From: msg.From, Subject: msg.Subject, ReceivedAt: msg.Date,
	}, uploads)
	if errors.Is(err, incoming.ErrEmailAlreadyAdded) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return len(docs), nil
}

func codeOf(err error) string {
	if code, _, ok := errs.CodeOf(err); ok {
		return code
	}
	return emailin.ErrFailed.Code()
}
