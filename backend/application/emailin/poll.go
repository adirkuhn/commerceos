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
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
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

// ReceiptRecorder marks the email a read receipt is about read
// (application/messagecenter.RecordReadReceiptUseCase).
type ReceiptRecorder interface {
	Execute(ctx context.Context, r mcDomain.ReadReceipt) (mcDomain.ReceiptOutcome, error)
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
	// Senders is the ignore list and the suppliers' addresses; Skipped
	// keeps the mails that became no document. Without them every mail
	// is added.
	Senders  emailin.SenderRepository
	Skipped  emailin.SkippedRepository
	// ParseReceipt reads a mail as a read receipt (ok false: it is none)
	// and Receipts marks the email it is about read. A receipt is never a
	// document. Without them a receipt is read like any other mail.
	ParseReceipt func(raw []byte) (r mcDomain.ReadReceipt, ok bool, err error)
	Receipts     ReceiptRecorder
	Notifier Notifier
	Outbox   eventrecord.Enqueuer
	Now      func() time.Time
}

// Poller reads every shop's due mailbox: each unread mail's documents
// become draft incoming documents (a mail without one is printed to a PDF
// first, when it reads like a bill or comes from a known supplier), then
// the mail is marked read and moved to the processed folder. Mail from an
// ignored sender, and mail without documents that is no bill, is skipped:
// marked read and moved too, and listed for a while (emailin.Skipped).
// A read receipt for an email the shop sent is no document: the email
// is marked read (when the receipt says displayed) and the receipt
// marked read and moved like any mail. A mail is added once only, by
// its Message-ID. When a mailbox cannot be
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

type outcome struct{ mails, documents, skipped, receipts int }

// mailResult is what one mail did.
type mailResult struct {
	documents        int
	skipped, receipt bool
}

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
		if p.d.Skipped != nil {
			if err := p.d.Skipped.PruneSkipped(ctx, now.Add(-emailin.SkippedKeptFor)); err != nil {
				return err
			}
		}
		return eventrecord.Record(ctx, p.d.Outbox, events.IncomingMailboxChecked, m.TenantID, eventrecord.Data{
			"ok": code == "", "mails": res.mails, "documents": res.documents, "skipped": res.skipped, "receipts": res.receipts,
			"error_code": code})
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
	ignored, err := p.ignored(ctx)
	if err != nil {
		return res, err
	}
	for _, env := range list {
		if env.Size > maxMail {
			continue
		}
		raw, err := box.Fetch(ctx, env.UID)
		if err != nil {
			return res, fmt.Errorf("%w: fetch: %v", emailin.ErrConnectFailed, err)
		}
		got, err := p.add(ctx, raw, ignored)
		if err != nil {
			return res, err
		}
		if got.skipped {
			res.skipped++
		}
		if got.receipt {
			res.receipts++
		}
		if err := box.Done(ctx, env.UID, m.ProcessedFolder); err != nil {
			return res, fmt.Errorf("%w: %v", emailin.ErrConnectFailed, err)
		}
		res.mails++
		res.documents += got.documents
	}
	return res, nil
}

// add turns one mail into documents; a mail added before adds none. A
// read receipt is taken first and never becomes one. A mail that cannot
// be read is skipped (and so marked read), not retried; so is one that
// is no bill (skipped reports it).
func (p *Poller) add(ctx context.Context, raw []byte, ignored []string) (mailResult, error) {
	if receipt, err := p.receipt(ctx, raw); receipt || err != nil {
		return mailResult{receipt: receipt}, err
	}
	msg, err := p.d.Parse(raw)
	if err != nil {
		log.Printf("email-in %s: skip an unreadable mail: %v", tenant.IDFromContext(ctx), err)
		return mailResult{}, nil
	}
	key := emailin.Key(msg.MessageID, raw)
	sender := emailin.Address(msg.From)
	if emailin.Ignored(ignored, sender) {
		return mailResult{skipped: true}, p.skip(ctx, key, msg, emailin.SkipIgnoredSender)
	}
	var uploads []appincoming.Upload
	for _, f := range msg.Files {
		if appincoming.Usable(f.Data) {
			uploads = append(uploads, appincoming.Upload{Name: f.Name, Data: f.Data})
		}
	}
	if len(uploads) == 0 {
		bill, err := p.bill(ctx, msg, sender)
		if err != nil {
			return mailResult{}, err
		}
		if !bill {
			return mailResult{skipped: true}, p.skip(ctx, key, msg, emailin.SkipNotABill)
		}
		body, err := p.d.BodyPDF(msg)
		if err != nil {
			return mailResult{}, fmt.Errorf("print the mail: %w", err)
		}
		uploads = []appincoming.Upload{{Name: bodyName, Data: body}}
	}
	docs, err := p.d.Documents.AddFromEmail(ctx, appincoming.EmailInput{
		Key: key, From: msg.From, Subject: msg.Subject, ReceivedAt: msg.Date,
	}, uploads)
	if errors.Is(err, incoming.ErrEmailAlreadyAdded) {
		return mailResult{}, nil
	}
	if err != nil {
		return mailResult{}, err
	}
	return mailResult{documents: len(docs)}, nil
}

// receipt takes raw when it is a read receipt (true): the email it is
// about is marked read when it is the shop's and the receipt says so.
// One that cannot be read, or is about no email of the shop's, marks
// nothing and is logged; either way it is no document and the mailbox
// goes on. Only a failure to keep it is an error (the mail stays unread,
// tried again next time).
func (p *Poller) receipt(ctx context.Context, raw []byte) (bool, error) {
	if p.d.ParseReceipt == nil || p.d.Receipts == nil {
		return false, nil
	}
	r, ok, err := p.d.ParseReceipt(raw)
	if !ok {
		return false, nil
	}
	tenantID := tenant.IDFromContext(ctx)
	if err != nil {
		log.Printf("email-in %s: a read receipt marks nothing: %v", tenantID, err)
		return true, nil
	}
	got, err := p.d.Receipts.Execute(ctx, r)
	if err != nil {
		return true, fmt.Errorf("keep the read receipt: %w", err)
	}
	if got != mcDomain.ReceiptMarkedRead {
		log.Printf("email-in %s: a read receipt marks nothing (%s)", tenantID, got)
	}
	return true, nil
}

// ignored is the shop's ignore list.
func (p *Poller) ignored(ctx context.Context) ([]string, error) {
	if p.d.Senders == nil {
		return nil, nil
	}
	var out []string
	err := tenant.WithTenant(ctx, p.d.DB, func(ctx context.Context) error {
		list, err := p.d.Senders.ListIgnored(ctx)
		for _, s := range list {
			out = append(out, s.Sender)
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the ignored senders: %w", err)
	}
	return out, nil
}

// bill reports whether a mail without documents is to be added: it reads
// like a bill, or its sender is a known supplier.
func (p *Poller) bill(ctx context.Context, msg emailin.Message, sender string) (bool, error) {
	if p.d.Senders == nil || emailin.LooksLikeBill(msg.Subject, msg.Text) {
		return true, nil
	}
	if sender == "" {
		return false, nil
	}
	known := false
	err := tenant.WithTenant(ctx, p.d.DB, func(ctx context.Context) (err error) {
		known, err = p.d.Senders.KnownSupplier(ctx, sender)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("look the sender up: %w", err)
	}
	return known, nil
}

// skip keeps a mail that becomes no document in the list of skipped
// mails; the mail is then marked read and moved like any other.
func (p *Poller) skip(ctx context.Context, key string, msg emailin.Message, reason emailin.SkipReason) error {
	log.Printf("email-in %s: skip a mail (%s)", tenant.IDFromContext(ctx), reason)
	if p.d.Skipped == nil {
		return nil
	}
	s := emailin.NewSkipped(key, msg, reason, p.d.Now().UTC())
	err := tenant.WithTenant(ctx, p.d.DB, func(ctx context.Context) error {
		return p.d.Skipped.RecordSkipped(ctx, s)
	})
	if err != nil {
		return fmt.Errorf("keep the skipped mail: %w", err)
	}
	return nil
}

func codeOf(err error) string {
	if code, _, ok := errs.CodeOf(err); ok {
		return code
	}
	return emailin.ErrFailed.Code()
}
