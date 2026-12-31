package documents

import (
	"context"
	"fmt"
	"html"
	"log"
	"strings"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/messaging"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type (
	// notifier tells the shop (application/notifications).
	notifier interface {
		Execute(ctx context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error)
	}
	// quoteOrderer makes a sales order of a quote (application/quotes).
	quoteOrderer interface {
		Execute(ctx context.Context, in appquotes.ConvertQuoteInput) (*appquotes.ConvertQuoteResult, error)
	}
)

// QuoteAnswering is a quote's online answering as the shop sees it.
type QuoteAnswering struct {
	Status quotes.Status
	Online quotes.Online
	// Settings are its workflow's: whether it can be answered online,
	// and whether the shop signs first.
	Settings workflows.QuoteSettings
}

// PublicQuote is a quote as its customer sees it through its link.
type PublicQuote struct {
	Document documents.Document
	Status   quotes.Status
	Online   quotes.Online
}

// Answerable reports whether the customer can still answer it.
func (p PublicQuote) Answerable() bool {
	return !p.Online.Answered() && p.Status != quotes.StatusExpired
}

// AnswerInput is how a customer accepts a quote.
type AnswerInput struct {
	Name, Email string
	// Signature is the canvas's "data:image/png;base64,..." URL.
	Signature     string
	IP, UserAgent string
}

// quoteOnline is the stored answering of quote id, in its own transaction.
func (s *Service) quoteOnline(ctx context.Context, id string) (*quotes.Online, error) {
	if s.d.QuoteOnline == nil {
		return &quotes.Online{QuoteID: id}, nil
	}
	var o *quotes.Online
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		o, err = s.d.QuoteOnline.Online(ctx, id)
		return err
	})
	return o, err
}

// quoteWorkflow is the workflow a quote follows: its customer's, else the
// shop's default.
func (s *Service) quoteWorkflow(ctx context.Context, q *quotes.Quote) (workflows.Workflow, error) {
	var chosen *string
	if q.Customer != nil {
		c, err := s.d.Customers.Execute(ctx, q.Customer.ID)
		if err != nil {
			return workflows.Workflow{}, err
		}
		chosen = c.Invoicing.WorkflowID
	}
	return s.workflow(ctx, chosen)
}

// QuoteAnswering is where quote id stands online.
func (s *Service) QuoteAnswering(ctx context.Context, id string) (*QuoteAnswering, error) {
	q, err := s.d.Quotes.Execute(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("quoteAnswering: %w", err)
	}
	w, err := s.quoteWorkflow(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("quoteAnswering: %w", err)
	}
	o, err := s.quoteOnline(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("quoteAnswering: %w", err)
	}
	return &QuoteAnswering{Status: q.Status(s.now()), Online: *o, Settings: w.Quotes}, nil
}

// SignQuoteAsShop puts the shop's signature on a final quote before it is
// sent, when its workflow lets the shop sign first.
func (s *Service) SignQuoteAsShop(ctx context.Context, id, name, signature string) (*QuoteAnswering, error) {
	q, err := s.d.Quotes.Execute(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("signQuoteAsShop: %w", err)
	}
	if q.IsDraft() {
		return nil, fmt.Errorf("signQuoteAsShop: %w", quotes.ErrQuoteIsDraft)
	}
	w, err := s.quoteWorkflow(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("signQuoteAsShop: %w", err)
	}
	if !w.Quotes.Signing || !w.Quotes.ShopSignsFirst {
		return nil, fmt.Errorf("signQuoteAsShop: %w", quotes.ErrShopSignsFirst)
	}
	img, err := quotes.DecodeSignatureDataURL(signature)
	if err != nil {
		return nil, fmt.Errorf("signQuoteAsShop: %w", err)
	}
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		o, err := s.d.QuoteOnline.Online(ctx, id)
		if err != nil {
			return err
		}
		o.TenantID = tenant.IDFromContext(ctx)
		if err := o.SignAsShop(quotes.Signature{Name: name, Image: img, SignedAt: s.now(), SignedBy: tenant.UserIDFromContext(ctx)}); err != nil {
			return err
		}
		if err := s.d.QuoteOnline.SaveOnline(ctx, o); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.QuoteShopSigned, id, eventrecord.Data{"number": quotes.Reference(q.Number)})
	})
	if err != nil {
		return nil, fmt.Errorf("signQuoteAsShop: %w", err)
	}
	return s.QuoteAnswering(ctx, id)
}

// QuoteOnlineEmail is the email a quote is sent with to be answered
// online: its workflow's, in the quote's language. {link} is left as
// typed: the link is made when the email goes out.
func (s *Service) QuoteOnlineEmail(ctx context.Context, id string) (*DocumentEmail, error) {
	d, w, err := s.onlineQuote(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("quoteOnlineEmail: %w", err)
	}
	var to []string
	if d.RecipientEmail != "" {
		to = []string{d.RecipientEmail}
	}
	if s.d.Emails == nil || w.OwnQuoteEmail(d.Language) {
		return &DocumentEmail{To: to, Subject: documents.FillQuoteText(d, w.QuoteEmailSubject(d.Language), ""),
			Body: documents.FillQuoteText(d, w.QuoteEmailBody(d.Language), ""), Language: d.Language}, nil
	}
	e, err := s.quoteOrderEmail(ctx, mcDomain.DefaultQuoteOnline, d, linkPlaceholder)
	if err != nil {
		return nil, fmt.Errorf("quoteOnlineEmail: %w", err)
	}
	return &DocumentEmail{To: to, Subject: e.Subject, Body: e.Text, Language: d.Language, TemplateKey: mcDomain.DefaultQuoteOnline}, nil
}

// onlineQuote is a final quote that can be sent to be answered online,
// with its workflow.
func (s *Service) onlineQuote(ctx context.Context, id string) (documents.Document, workflows.Workflow, error) {
	q, err := s.d.Quotes.Execute(ctx, id)
	if err != nil {
		return documents.Document{}, workflows.Workflow{}, err
	}
	if q.Answer != "" {
		return documents.Document{}, workflows.Workflow{}, quotes.ErrQuoteAnswered
	}
	w, err := s.quoteWorkflow(ctx, q)
	if err != nil {
		return documents.Document{}, workflows.Workflow{}, err
	}
	if !w.Quotes.Signing || s.d.QuoteOnline == nil {
		return documents.Document{}, workflows.Workflow{}, quotes.ErrSigningOff
	}
	d, err := s.finalQuote(ctx, id)
	return d, w, err
}

// newQuoteLink gives quote id a new link to be answered online (replacing
// the last) and returns its address.
func (s *Service) newQuoteLink(ctx context.Context, id string) (string, error) {
	d, w, err := s.onlineQuote(ctx, id)
	if err != nil {
		return "", err
	}
	var token string
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		o, err := s.d.QuoteOnline.Online(ctx, id)
		if err != nil {
			return err
		}
		o.TenantID = tenant.IDFromContext(ctx)
		if token, err = o.NewLink(s.now(), w.Quotes.LinkDays); err != nil {
			return err
		}
		if err := s.d.QuoteOnline.SaveOnline(ctx, o); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.QuoteLinkCreated, id, eventrecord.Data{"number": d.Number, "expires_at": o.LinkExpiresAt})
	})
	if err != nil {
		return "", err
	}
	return strings.TrimRight(s.d.OnlineURL, "/") + "/q/" + token, nil
}

// withQuoteLink is an email with the link to answer a quote online: in
// its text where it names {link}, and as a button under it in the shop's
// main colour (look, #387).
func withQuoteLink(msg messaging.Message, d documents.Document, link string, look mcDomain.EmailLook) messaging.Message {
	vars := look.Variables()
	msg.HTMLBody = strings.ReplaceAll(msg.HTMLBody, html.EscapeString("{link}"), html.EscapeString(link))
	msg.HTMLBody += fmt.Sprintf(`<p><a href="%s" style="display:inline-block;padding:10px 18px;border-radius:6px;background:%s;color:%s;text-decoration:none">%s</a></p>`+
		`<p style="font-size:12px;color:#6b7280">%s</p>`, html.EscapeString(link), vars["brand_color"], vars["brand_text_color"],
		html.EscapeString(documents.QuoteLinkLabel(d.Language)), html.EscapeString(link))
	return msg
}

// emailLookReader is the shop's look in its emails
// (domain/messagecenter.EmailLookRepository narrowed to reading).
type emailLookReader interface {
	Get(ctx context.Context) (mcDomain.EmailLook, error)
}

// WithEmailLook gives the quote email's button the shop's main colour
// (#387).
func (s *Service) WithEmailLook(l emailLookReader) *Service {
	d := s.d
	d.EmailLook = l
	return &Service{d: d}
}

// emailLook is the shop's look, in its own transaction; the built-in one
// when none is wired.
func (s *Service) emailLook(ctx context.Context) (mcDomain.EmailLook, error) {
	if s.d.EmailLook == nil {
		return mcDomain.EmailLook{}, nil
	}
	var out mcDomain.EmailLook
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		out, err = s.d.EmailLook.Get(ctx)
		return err
	})
	return out, err
}

// openQuote is the quote a link opens, in its shop's context; a wrong
// or expired link is ErrLinkNotFound.
func (s *Service) openQuote(ctx context.Context, token string) (context.Context, *quotes.Quote, *quotes.Online, error) {
	if s.d.QuoteOnline == nil || token == "" {
		return nil, nil, nil, quotes.ErrLinkNotFound
	}
	var o *quotes.Online
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.d.DB, func(ctx context.Context) error {
		var err error
		o, err = s.d.QuoteOnline.ByTokenHash(ctx, quotes.HashToken(token))
		return err
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if !o.Opens(token, s.now()) {
		return nil, nil, nil, quotes.ErrLinkNotFound
	}
	shop := tenant.AsTenant(ctx, o.TenantID)
	q, err := s.d.Quotes.Execute(shop, o.QuoteID)
	if err != nil {
		return nil, nil, nil, quotes.ErrLinkNotFound
	}
	w, err := s.quoteWorkflow(shop, q)
	if err != nil {
		return nil, nil, nil, err
	}
	if !w.Quotes.Signing {
		return nil, nil, nil, quotes.ErrLinkNotFound
	}
	return shop, q, o, nil
}

// OpenQuote is the quote a link opens, as its customer sees it.
func (s *Service) OpenQuote(ctx context.Context, token string) (*PublicQuote, error) {
	shop, q, o, err := s.openQuote(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("openQuote: %w", err)
	}
	d, err := s.quoteDocument(shop, q.ID)
	if err != nil {
		return nil, fmt.Errorf("openQuote: %w", err)
	}
	return &PublicQuote{Document: d, Status: q.Status(s.now()), Online: *o}, nil
}

// PreviewQuote is quote id as its customer sees it online, for the shop.
func (s *Service) PreviewQuote(ctx context.Context, id string) (*PublicQuote, error) {
	q, err := s.d.Quotes.Execute(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("previewQuote: %w", err)
	}
	if q.IsDraft() {
		return nil, fmt.Errorf("previewQuote: %w", quotes.ErrQuoteIsDraft)
	}
	d, err := s.quoteDocument(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("previewQuote: %w", err)
	}
	o, err := s.quoteOnline(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("previewQuote: %w", err)
	}
	return &PublicQuote{Document: d, Status: q.Status(s.now()), Online: *o}, nil
}

// OpenQuotePDF is the quote a link opens as a PDF, signed once accepted.
func (s *Service) OpenQuotePDF(ctx context.Context, token string) (*File, error) {
	shop, q, _, err := s.openQuote(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("openQuotePDF: %w", err)
	}
	return s.QuotePDF(shop, q.ID)
}

// AcceptQuote is the customer accepting a quote through its link with
// their signature. The shop is told, both get the signed PDF, and its
// workflow may make a sales order of it.
func (s *Service) AcceptQuote(ctx context.Context, token string, in AnswerInput) (*PublicQuote, error) {
	img, err := quotes.DecodeSignatureDataURL(in.Signature)
	if err != nil {
		return nil, fmt.Errorf("acceptQuote: %w", err)
	}
	sig := quotes.Signature{Name: in.Name, Email: in.Email, Image: img, IP: in.IP, UserAgent: in.UserAgent, SignedAt: s.now()}
	shop, q, err := s.answer(ctx, token, func(o *quotes.Online) error { return o.Accept(sig) }, events.QuoteAccepted)
	if err != nil {
		return nil, fmt.Errorf("acceptQuote: %w", err)
	}
	number := quotes.Reference(q.Number)
	s.notify(shop, notificationsDomain.TypeQuoteAccepted, number, "", q.ID)
	if err := s.mailSigned(shop, q, strings.TrimSpace(in.Email)); err != nil {
		log.Printf("acceptQuote %s: mail the signed quote: %v", q.ID, err)
	}
	s.autoOrder(shop, q)
	return s.OpenQuote(ctx, token)
}

// RejectQuote is the customer declining a quote through its link.
func (s *Service) RejectQuote(ctx context.Context, token, reason string) (*PublicQuote, error) {
	shop, q, err := s.answer(ctx, token, func(o *quotes.Online) error { return o.Reject(reason, s.now()) }, events.QuoteRejected)
	if err != nil {
		return nil, fmt.Errorf("rejectQuote: %w", err)
	}
	s.notify(shop, notificationsDomain.TypeQuoteRejected, quotes.Reference(q.Number), "", q.ID)
	return s.OpenQuote(ctx, token)
}

// answer records the customer's answer through a link, once: refused
// when the quote ran out.
func (s *Service) answer(ctx context.Context, token string, apply func(*quotes.Online) error, action events.ActionType) (context.Context, *quotes.Quote, error) {
	shop, q, _, err := s.openQuote(ctx, token)
	if err != nil {
		return nil, nil, err
	}
	if q.Status(s.now()) == quotes.StatusExpired {
		return nil, nil, quotes.ErrLinkNotFound
	}
	err = tenant.WithTenant(shop, s.d.DB, func(ctx context.Context) error {
		o, err := s.d.QuoteOnline.Online(ctx, q.ID)
		if err != nil {
			return err
		}
		if err := apply(o); err != nil {
			return err
		}
		if err := s.d.QuoteOnline.SaveOnline(ctx, o); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, action, q.ID, eventrecord.Data{"number": quotes.Reference(q.Number)})
	})
	if err != nil {
		return nil, nil, err
	}
	return shop, q, nil
}

// notify tells the shop; a failure is logged, the answer stands.
func (s *Service) notify(ctx context.Context, t notificationsDomain.Type, number, errText, quoteID string) {
	if s.d.Notifier == nil {
		return
	}
	params := map[string]any{"number": number}
	if errText != "" {
		params["error"] = errText
	}
	if _, err := s.d.Notifier.Execute(ctx, appnotifications.CreateNotificationInput{Type: t, Params: params, Link: "/quotes?quote=" + quoteID}); err != nil {
		log.Printf("quote %s: notify %s: %v", quoteID, t, err)
	}
}

// mailSigned emails the signed quote to whoever accepted it and to the
// shop.
func (s *Service) mailSigned(ctx context.Context, q *quotes.Quote, signer string) error {
	d, err := s.quoteDocument(ctx, q.ID)
	if err != nil {
		return err
	}
	pdf, err := s.render(ctx, d)
	if err != nil {
		return err
	}
	to := []string{signer}
	if shop := strings.TrimSpace(d.Sender.Email); shop != "" && !strings.EqualFold(shop, signer) {
		to = append(to, shop)
	}
	subject, body, html, err := s.signedQuoteMessage(ctx, d)
	if err != nil {
		return err
	}
	msg, err := checkSend(SendInput{To: signer, Subject: subject, Message: body})
	if err != nil {
		return err
	}
	if html != "" {
		msg.HTMLBody, msg.Body = html, body
	}
	msg.Attachments = []messaging.Attachment{{Filename: pdf.Name, ContentType: "application/pdf", Data: pdf.Data}}
	msg = fromSender(msg, d.Sender)
	for i, addr := range to {
		msg.To = addr
		kept := keptAs{source: mcDomain.SentEmailSourceSignedQuote}
		if i == 0 {
			kept.customerID = deref(q.CustomerID())
		}
		if err := s.mailKept(ctx, msg, kept); err != nil {
			return err
		}
	}
	return nil
}

// autoOrder makes a sales order of an accepted quote when its workflow
// says so; a failure tells the shop instead.
func (s *Service) autoOrder(ctx context.Context, q *quotes.Quote) {
	w, err := s.quoteWorkflow(ctx, q)
	if err != nil || !w.Quotes.AutoOrder || w.Quotes.OrderWarehouseID == nil || s.d.QuoteOrders == nil {
		return
	}
	if _, err := s.d.QuoteOrders.Execute(ctx, appquotes.ConvertQuoteInput{QuoteID: q.ID, WarehouseID: *w.Quotes.OrderWarehouseID}); err != nil {
		log.Printf("quote %s: order on accept: %v", q.ID, err)
		s.notify(ctx, notificationsDomain.TypeQuoteOrderFailed, quotes.Reference(q.Number), errorText(err), q.ID)
	}
}

// errorText is an error as the shop reads it: its message, not its chain.
func errorText(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		return msg[i+2:]
	}
	return msg
}
