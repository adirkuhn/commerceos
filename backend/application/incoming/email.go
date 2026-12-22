package incoming

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrEmailsOff means the service was built without a place to keep mails.
var ErrEmailsOff = errors.New("incoming: mails are not kept by this service")

// EmailInput is a mail whose documents are added: Key tells it apart
// (emailin.Key), the rest is shown on its documents.
type EmailInput struct {
	Key        string
	From       string
	Subject    string
	ReceivedAt time.Time
}

// SenderIgnorer keeps the mailbox's ignore list (domain/emailin).
type SenderIgnorer interface {
	AddIgnored(ctx context.Context, s *emailin.IgnoredSender) error
}

// WithIgnoredSenders lets a mailed draft's sender be ignored from now on
// (IgnoreSender).
func (s *Service) WithIgnoredSenders(r SenderIgnorer) *Service {
	s.ignored = r
	return s
}

// IgnoreSender puts the address a draft was mailed from on the mailbox's
// ignore list and deletes the draft, all or none: its mails become no
// documents from now on. Only a mailed draft without payments: one
// booked is incoming.ErrNotDraft, one paid incoming.ErrHasPayments, one
// not mailed incoming.ErrNotMailed, and nothing changes.
func (s *Service) IgnoreSender(ctx context.Context, id string) error {
	if s.ignored == nil {
		return ErrEmailsOff
	}
	var urls []string
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		address := ""
		if d.Email != nil {
			address = emailin.Address(d.Email.From)
		}
		switch {
		case address == "":
			return incoming.ErrNotMailed
		case d.Status != incoming.Draft:
			return incoming.ErrNotDraft
		case len(d.Payments) > 0:
			return incoming.ErrHasPayments
		}
		entry := &emailin.IgnoredSender{TenantID: d.TenantID, Sender: address, CreatedAt: s.now().UTC()}
		if err := s.ignored.AddIgnored(ctx, entry); err != nil {
			return err
		}
		if urls, err = s.deleteDraft(ctx, *d); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingSenderIgnored, entry.ID,
			eventrecord.Data{"domain": false, "source": "document", "document_id": d.ID})
	})
	if err != nil {
		return fmt.Errorf("ignoreSender: %w", err)
	}
	for _, u := range urls {
		s.deleteFile(ctx, u)
	}
	return nil
}

// WithEmails lets documents come in by mail.
func (s *Service) WithEmails(repo incoming.EmailRepository) *Service {
	s.emails = repo
	return s
}

// Usable reports whether a file can be added as a document: its type, as
// read from its bytes, and its size.
func Usable(data []byte) bool {
	return incoming.CheckFile(Sniff(data), int64(len(data))) == nil
}

// AddFromEmail adds a mail's files, each as a draft purchase invoice of
// its own that is then read like an upload, all or none. A file stored
// already (the same file mailed or uploaded before, by its sha256; the
// same file twice in the mail) is not stored again: the mail is linked to
// the document holding it, as a source id. A mail added before is
// refused with incoming.ErrEmailAlreadyAdded and nothing is kept. It
// returns the documents added.
func (s *Service) AddFromEmail(ctx context.Context, mail EmailInput, uploads []Upload) ([]incoming.Document, error) {
	if s.emails == nil {
		return nil, ErrEmailsOff
	}
	if len(uploads) == 0 {
		return nil, fmt.Errorf("addFromEmail: %w", incoming.ErrFileType)
	}
	files, err := s.store(ctx, uploads)
	if err != nil {
		return nil, fmt.Errorf("addFromEmail: %w", err)
	}
	var out []incoming.Document
	var linked []stored
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		out, linked = nil, nil
		now := s.now().UTC()
		email := incoming.NewEmail(tenant.IDFromContext(ctx), strings.TrimSpace(mail.Key), mail.From, mail.Subject, mail.ReceivedAt, now)
		if err := s.emails.CreateEmail(ctx, &email); err != nil {
			return err
		}
		shop, err := s.shop.Get(ctx)
		if err != nil {
			return err
		}
		cur := firstOf(shop.DefaultCurrency, "EUR")
		fresh, err := s.linkMailed(ctx, email, files)
		if err != nil {
			return err
		}
		for i, f := range files {
			if !fresh[i] {
				linked = append(linked, f)
				continue
			}
			d, err := incoming.New(email.TenantID, incoming.PurchaseInvoice, cur, now)
			if err != nil {
				return err
			}
			d.Email = &email
			if err := s.repo.Create(ctx, d); err != nil {
				return err
			}
			a := f.att
			a.DocumentID, a.CreatedAt = d.ID, now
			if err := s.repo.AddAttachment(ctx, &a); err != nil {
				return err
			}
			got, err := s.repo.Get(ctx, d.ID)
			if err != nil {
				return err
			}
			if err := s.requestRead(ctx, *got, false, false); err != nil {
				return err
			}
			if err := eventrecord.Record(ctx, s.outbox, events.IncomingDocumentCreated, d.ID,
				eventrecord.Data{"kind": string(d.Kind), "files": 1, "source": "email"}); err != nil {
				return err
			}
			out = append(out, *got)
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingEmailAdded, email.ID, eventrecord.Data{"documents": len(out), "linked": len(linked)})
	})
	if err != nil {
		s.drop(ctx, files)
		return nil, fmt.Errorf("addFromEmail: %w", err)
	}
	s.drop(ctx, linked)
	return out, nil
}

// linkMailed links the mail's files stored already to the document
// holding each, and says which files are new. A file twice in the mail
// is new once.
func (s *Service) linkMailed(ctx context.Context, email incoming.Email, files []stored) ([]bool, error) {
	fresh := make([]bool, len(files))
	seen := map[string]bool{}
	var cands []incoming.Candidate
	var at []int
	for i, f := range files {
		if seen[f.att.SHA256] {
			continue
		}
		seen[f.att.SHA256] = true
		fresh[i] = true
		cands = append(cands, incoming.Candidate{Kind: incoming.PurchaseInvoice, Files: []string{f.att.SHA256}, Source: incoming.SourceEmail})
		at = append(at, i)
	}
	if s.dedupe == nil {
		return fresh, nil
	}
	matches, err := Finder{Store: s.dedupe.Store}.FindExisting(ctx, cands)
	if err != nil {
		return nil, err
	}
	for _, m := range matches {
		i := at[m.Index]
		fresh[i] = false
		ref := dedupe.Ref{Entity: incoming.RefEntity, EntityID: m.ID, Source: incoming.SourceEmail, ExternalID: email.Key + ":" + files[i].att.SHA256}
		if err := s.linkSource(ctx, m.ID, incoming.SourceEmail, []dedupe.Ref{ref}); err != nil {
			return nil, err
		}
	}
	return fresh, nil
}
