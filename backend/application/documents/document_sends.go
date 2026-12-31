package documents

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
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
	// TemplateKey is the Message Center template the words are from
	// (#409); "" for the standard words or a workflow's own.
	TemplateKey string
}

// sendable is how one kind of document is sent and recorded.
type sendable struct {
	repo docsend.Repository
	// doc is the document as printed; refused when it cannot be sent.
	doc                        func(ctx context.Context, id string) (documents.Document, error)
	sent, scheduled, cancelled events.ActionType
	// source is what its emails are in the Sent list.
	source mcDomain.SentEmailSource
}

func (s *Service) sendable(kind SendKind) (sendable, error) {
	switch kind {
	case SendQuote:
		if s.d.QuoteSends == nil {
			return sendable{}, ErrNoSends
		}
		return sendable{repo: s.d.QuoteSends, doc: s.finalQuote,
			sent: events.QuoteSent, scheduled: events.QuoteSendScheduled, cancelled: events.QuoteSendCancelled,
			source: mcDomain.SentEmailSourceQuote}, nil
	case SendOrder:
		if s.d.OrderSends == nil {
			return sendable{}, ErrNoSends
		}
		return sendable{repo: s.d.OrderSends, doc: s.orderDocument,
			sent: events.SalesOrderSent, scheduled: events.SalesOrderSendScheduled, cancelled: events.SalesOrderSendCancelled,
			source: mcDomain.SentEmailSourceOrder}, nil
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
	var to []string
	if d.RecipientEmail != "" {
		to = []string{d.RecipientEmail}
	}
	out := &DocumentEmail{To: to, Language: d.Language}
	if s.d.Emails == nil {
		out.Subject, out.Body = documents.DefaultEmail(d)
		return out, nil
	}
	out.TemplateKey = quoteOrderKey(k.source, false)
	e, err := s.quoteOrderEmail(ctx, out.TemplateKey, d, "")
	if err != nil {
		return nil, fmt.Errorf("documentEmail: %w", err)
	}
	out.Subject, out.Body = e.Subject, e.Text
	return out, nil
}

// SendDocument sends a quote or an order confirmation: emails it now,
// plans the email for later, or records that the shop sent it itself.
// The send is kept before its email goes, so a repeat of the same action
// (its idempotency key) gets this send back instead of a second email.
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
	var prev *docsend.Send
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		snd.TenantID = tenant.IDFromContext(ctx)
		var err error
		if prev, err = k.repo.Create(ctx, snd); err != nil || prev != nil || snd.Sending() {
			return err
		}
		return s.recordSend(ctx, k, d.Number, *snd)
	})
	if err != nil {
		return nil, fmt.Errorf("sendDocument: %w", err)
	}
	if prev != nil {
		if !snd.SameAs(*prev) {
			return nil, fmt.Errorf("sendDocument: %w", docsend.ErrKeyReused)
		}
		return prev, nil
	}
	if snd.Sending() {
		to, _ := docsend.CleanRecipients(in.Recipients)
		if err := s.finishDocumentEmail(ctx, k, d.Number, snd, s.emailWithLink(ctx, k, d, snd, to, in.Subject, in.Body)); err != nil {
			return nil, fmt.Errorf("sendDocument: %w", err)
		}
	}
	return snd, nil
}

// emailWithLink emails the document, with a fresh link to answer it
// online when the send asks for one; snd keeps each email's Message-ID.
func (s *Service) emailWithLink(ctx context.Context, k sendable, d documents.Document, snd *docsend.Send, to []string, subject, body string) error {
	link := ""
	if snd.Online {
		var err error
		if link, err = s.newQuoteLink(ctx, snd.DocumentID); err != nil {
			return err
		}
	}
	var err error
	snd.MessageIDs, err = s.emailDocument(ctx, k.source, d, to, subject, body, link)
	return err
}

// finishDocumentEmail records how a claimed email ended: failed (sent is
// the email's error, returned) or sent, announced. When an email went
// but could not be recorded, the send stays claimed -- shown as unknown,
// never sent again by itself -- rather than reported failed and sent
// twice.
func (s *Service) finishDocumentEmail(ctx context.Context, k sendable, number string, snd *docsend.Send, sent error) error {
	if sent != nil {
		snd.MarkFailed(s.now(), sent)
		err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error { return k.repo.Update(ctx, snd) })
		if err != nil {
			log.Printf("document send %s: failed, not recorded: %v", snd.ID, err)
		}
		return sent
	}
	snd.MarkSent(s.now())
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if err := k.repo.Update(ctx, snd); err != nil {
			return err
		}
		return s.recordSend(ctx, k, number, *snd)
	})
	if err != nil {
		log.Printf("document send %s: sent, not recorded: %v", snd.ID, err)
		snd.SentAt = nil
	}
	return nil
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
// scheduler's run). The send is claimed first, so it goes once even when
// two runs or a cancel meet; a send no longer waiting, or not due yet, is
// left alone.
func (s *Service) SendPlannedDocument(ctx context.Context, kind SendKind, id, sendID string) error {
	k, err := s.sendable(kind)
	if err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	var snd *docsend.Send
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		snd, err = k.repo.Claim(ctx, id, sendID, s.now())
		return err
	})
	if err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	if snd == nil {
		return nil
	}
	d, err := k.doc(ctx, id)
	if err == nil {
		err = s.emailWithLink(ctx, k, d, snd, snd.Recipients, snd.Subject, snd.Body)
	}
	if err := s.finishDocumentEmail(ctx, k, d.Number, snd, err); err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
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
// the link to answer it online when there is one. It returns the
// Message-ID of each email it sent or tried, in the order of to.
func (s *Service) emailDocument(ctx context.Context, source mcDomain.SentEmailSource, d documents.Document, to []string, subject, body, link string) ([]string, error) {
	msg, err := checkSend(SendInput{To: firstOr(to), Subject: subject, Message: body})
	if err != nil {
		return nil, err
	}
	msg, templated, err := s.quoteOrderMessage(ctx, source, d, msg, subject, body, link)
	if err != nil {
		return nil, err
	}
	if link != "" && !templated { // the template has its own button
		look, err := s.emailLook(ctx)
		if err != nil {
			return nil, err
		}
		msg = withQuoteLink(msg, d, link, look)
	}
	pdf, err := s.render(ctx, d)
	if err != nil {
		return nil, err
	}
	msg.Attachments = []messaging.Attachment{{Filename: pdf.Name, ContentType: "application/pdf", Data: pdf.Data}}
	return s.mailEach(ctx, source, fromSender(msg, d.Sender), to)
}
