package documents

import (
	"context"
	"errors"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SendKind names the documents sent through docsend: quotes and order
// confirmations. (An invoice has sends of its own, see SendIssued.)
type SendKind string

const (
	SendQuote SendKind = "quote"
	SendOrder SendKind = "order"
)

// ErrNoSends: the shop's sends of this kind are not kept here.
var ErrNoSends = errors.New("documents: sends of this kind are not kept")

// DocumentEmail is what the send form starts from: the address the
// document goes to by default, and its standard email in the document's
// language.
type DocumentEmail struct {
	To       []string
	Subject  string
	Body     string
	Language string
}

// sendable is how one kind of document is sent and recorded.
type sendable struct {
	repo docsend.Repository
	// doc is the document as printed; refused when it cannot be sent.
	doc                        func(ctx context.Context, id string) (documents.Document, error)
	sent, scheduled, cancelled events.ActionType
}

func (s *Service) sendable(kind SendKind) (sendable, error) {
	switch kind {
	case SendQuote:
		if s.d.QuoteSends == nil {
			return sendable{}, ErrNoSends
		}
		return sendable{repo: s.d.QuoteSends, doc: s.finalQuote,
			sent: events.QuoteSent, scheduled: events.QuoteSendScheduled, cancelled: events.QuoteSendCancelled}, nil
	case SendOrder:
		if s.d.OrderSends == nil {
			return sendable{}, ErrNoSends
		}
		return sendable{repo: s.d.OrderSends, doc: s.orderDocument,
			sent: events.SalesOrderSent, scheduled: events.SalesOrderSendScheduled, cancelled: events.SalesOrderSendCancelled}, nil
	}
	return sendable{}, ErrNoSends
}

// finalQuote is a quote that can be sent: a final one.
func (s *Service) finalQuote(ctx context.Context, id string) (documents.Document, error) {
	d, err := s.quoteDocument(ctx, id)
	if err != nil {
		return documents.Document{}, err
	}
	if d.Draft {
		return documents.Document{}, quotes.ErrQuoteIsDraft
	}
	return d, nil
}

// DocumentEmail is the email a quote or an order confirmation is sent
// with unless changed.
func (s *Service) DocumentEmail(ctx context.Context, kind SendKind, id string) (*DocumentEmail, error) {
	k, err := s.sendable(kind)
	if err != nil {
		return nil, fmt.Errorf("documentEmail: %w", err)
	}
	d, err := k.doc(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("documentEmail: %w", err)
	}
	subject, body := documents.DefaultEmail(d)
	var to []string
	if d.RecipientEmail != "" {
		to = []string{d.RecipientEmail}
	}
	return &DocumentEmail{To: to, Subject: subject, Body: body, Language: d.Language}, nil
}

// SendDocument sends a quote or an order confirmation: emails it now,
// plans the email for later, or records that the shop sent it itself.
func (s *Service) SendDocument(ctx context.Context, kind SendKind, id string, in docsend.Request) (*docsend.Send, error) {
	k, err := s.sendable(kind)
	if err != nil {
		return nil, fmt.Errorf("sendDocument: %w", err)
	}
	d, err := k.doc(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("sendDocument: %w", err)
	}
	snd, err := docsend.New(id, in, tenant.UserIDFromContext(ctx), s.now())
	if err != nil {
		return nil, fmt.Errorf("sendDocument: %w", err)
	}
	if snd.Online {
		if kind != SendQuote {
			return nil, fmt.Errorf("sendDocument: %w", quotes.ErrSigningOff)
		}
		if _, _, err := s.onlineQuote(ctx, id); err != nil {
			return nil, fmt.Errorf("sendDocument: %w", err)
		}
	}
	if snd.Method == docsend.Email && !snd.Waiting() {
		link := ""
		if snd.Online {
			if link, err = s.newQuoteLink(ctx, id); err != nil {
				return nil, fmt.Errorf("sendDocument: %w", err)
			}
		}
		to, _ := docsend.CleanRecipients(in.Recipients)
		if err := s.emailDocument(ctx, d, to, in.Subject, in.Body, link); err != nil {
			return nil, fmt.Errorf("sendDocument: %w", err)
		}
	}
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		snd.TenantID = tenant.IDFromContext(ctx)
		if err := k.repo.Create(ctx, snd); err != nil {
			return err
		}
		return s.recordSend(ctx, k, d.Number, *snd)
	})
	if err != nil {
		return nil, fmt.Errorf("sendDocument: %w", err)
	}
	return snd, nil
}

// DocumentSends is how a quote or an order confirmation was (or will be)
// sent, oldest first.
func (s *Service) DocumentSends(ctx context.Context, kind SendKind, id string) ([]docsend.Send, error) {
	k, err := s.sendable(kind)
	if err != nil {
		return nil, fmt.Errorf("documentSends: %w", err)
	}
	var out []docsend.Send
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		out, err = k.repo.List(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("documentSends: %w", err)
	}
	return out, nil
}

// CancelDocumentSend stops a planned email from going out.
func (s *Service) CancelDocumentSend(ctx context.Context, kind SendKind, id, sendID string) (*docsend.Send, error) {
	k, err := s.sendable(kind)
	if err != nil {
		return nil, fmt.Errorf("cancelDocumentSend: %w", err)
	}
	var snd *docsend.Send
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		if snd, err = k.repo.Get(ctx, id, sendID); err != nil {
			return err
		}
		if err := snd.Cancel(s.now()); err != nil {
			return err
		}
		if err := k.repo.Update(ctx, snd); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, k.cancelled, id)
	})
	if err != nil {
		return nil, fmt.Errorf("cancelDocumentSend: %w", err)
	}
	return snd, nil
}

// SendPlannedDocument emails a planned send once its time has come (the
// scheduler's run); a send no longer waiting, or not due yet, is left
// alone.
func (s *Service) SendPlannedDocument(ctx context.Context, kind SendKind, id, sendID string) error {
	k, err := s.sendable(kind)
	if err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	var snd *docsend.Send
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		snd, err = k.repo.Get(ctx, id, sendID)
		return err
	})
	if err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	now := s.now()
	if !snd.DueAt(now) {
		return nil
	}
	d, err := k.doc(ctx, id)
	if err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	link := ""
	if snd.Online {
		if link, err = s.newQuoteLink(ctx, id); err != nil {
			return fmt.Errorf("sendPlanned: %w", err)
		}
	}
	if err := s.emailDocument(ctx, d, snd.Recipients, snd.Subject, snd.Body, link); err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	snd.MarkSent(now)
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if err := k.repo.Update(ctx, snd); err != nil {
			return err
		}
		return s.recordSend(ctx, k, d.Number, *snd)
	})
	if err != nil {
		return fmt.Errorf("sendPlanned: sent, not recorded: %w", err)
	}
	return nil
}

// DueDocumentSends is, across every shop, the planned emails of a kind
// whose time has come at now.
func (s *Service) DueDocumentSends(ctx context.Context, kind SendKind) ([]docsend.Due, error) {
	k, err := s.sendable(kind)
	if err != nil {
		return nil, fmt.Errorf("dueDocumentSends: %w", err)
	}
	var out []docsend.Due
	err = tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.d.DB, func(ctx context.Context) error {
		var err error
		out, err = k.repo.Due(ctx, s.now())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("dueDocumentSends: %w", err)
	}
	return out, nil
}

// record announces a send: planned, or gone (never to whom).
func (s *Service) recordSend(ctx context.Context, k sendable, number string, snd docsend.Send) error {
	if snd.Waiting() {
		return eventrecord.Record(ctx, s.d.Outbox, k.scheduled, snd.DocumentID, eventrecord.Data{"number": number})
	}
	return eventrecord.Record(ctx, s.d.Outbox, k.sent, snd.DocumentID, eventrecord.Data{
		"number": number, "method": string(snd.Method), "planned": snd.ScheduledFor != nil})
}

// emailDocument emails the document to each address with its PDF, and
// the link to answer it online when there is one.
func (s *Service) emailDocument(ctx context.Context, d documents.Document, to []string, subject, body, link string) error {
	msg, err := checkSend(SendInput{To: firstOr(to), Subject: subject, Message: body})
	if err != nil {
		return err
	}
	if link != "" {
		msg = withQuoteLink(msg, d, link)
	}
	pdf, err := s.render(ctx, d)
	if err != nil {
		return err
	}
	msg.Attachments = []messaging.Attachment{{Filename: pdf.Name, ContentType: "application/pdf", Data: pdf.Data}}
	msg = fromSender(msg, d.Sender)
	for _, addr := range to {
		msg.To = addr
		if err := s.d.Mailer.Send(ctx, msg); err != nil {
			return err
		}
	}
	return nil
}
