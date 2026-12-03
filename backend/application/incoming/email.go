package incoming

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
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
// its own that is then read like an upload, all or none. A mail added
// before is refused with incoming.ErrEmailAlreadyAdded and nothing is
// kept.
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
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		out = nil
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
		for _, f := range files {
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
		return eventrecord.Record(ctx, s.outbox, events.IncomingEmailAdded, email.ID, eventrecord.Data{"documents": len(files)})
	})
	if err != nil {
		s.drop(ctx, files)
		return nil, fmt.Errorf("addFromEmail: %w", err)
	}
	return out, nil
}
