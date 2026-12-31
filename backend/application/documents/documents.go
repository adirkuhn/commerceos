// Package documents prints and sends a shop's sales documents: an
// invoice, credit note or quote as a PDF in its layout, emailed with the
// PDF attached, and a layout's preview.
package documents

import (
	"context"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/messaging"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/senders"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var (
	ErrInvalidRecipient = errs.New("DOCUMENT_INVALID_RECIPIENT", "send it to one valid email address")
	ErrSubjectRequired  = errs.New("DOCUMENT_SUBJECT_REQUIRED", "an email needs a subject")
	ErrMessageTooLong   = errs.New("DOCUMENT_MESSAGE_TOO_LONG", "the message can be at most 10000 characters")
	// ErrNoEmail: the shop has no email connection and the platform sends
	// no email either.
	ErrNoEmail = errs.New("DOCUMENT_NO_EMAIL", "connect an email account first")
)

const maxMessage = 10000

// Renderer draws a document in a layout (infrastructure/pdf/docpdf).
type Renderer interface {
	Render(d documents.Document, l layouts.Layout) ([]byte, error)
	Filename(d documents.Document) string
	// RenderPNG draws the first page as an image (the layout editor's
	// preview).
	RenderPNG(d documents.Document, l layouts.Layout) ([]byte, error)
}

// Each reader runs in a transaction of its own (another module's use case).
type (
	invoiceReader interface {
		Get(ctx context.Context, id string) (*invoices.Invoice, error)
	}
	orderReader interface {
		Execute(ctx context.Context, id string) (*appoms.GetSalesOrderResult, error)
	}
	quoteReader interface {
		Execute(ctx context.Context, id string) (*quotes.Quote, error)
	}
	catalogReader interface {
		Execute(ctx context.Context, in apppms.ListPriceListInput) (*apppms.ListPriceListResult, error)
	}
	vatCodeLister interface {
		Execute(ctx context.Context) ([]vat.Code, error)
	}
	customerReader interface {
		Execute(ctx context.Context, id string) (*customersDomain.Customer, error)
	}
	companyReader interface {
		Execute(ctx context.Context) (*settingsDomain.CompanyProfile, error)
	}
	shopReader interface {
		Execute(ctx context.Context) (*settingsDomain.TenantSettings, error)
	}
	layoutLister interface {
		List(ctx context.Context) ([]layouts.Layout, error)
	}
	workflowLister interface {
		Stored(ctx context.Context) ([]workflows.Workflow, error)
	}
	// numberPeeker reads which number an invoice series gives next
	// (the invoice repository; runs in the caller's transaction).
	numberPeeker interface {
		PeekNumber(ctx context.Context, format string, year int) (int, error)
	}
	// senderReader reads a sender identity, archived ones too
	// (application/senders).
	senderReader interface {
		Get(ctx context.Context, id string) (*senders.Identity, error)
	}
	// checkoutPayments says whether an invoice's order was paid at
	// checkout with its payment not recorded (application/invoices).
	checkoutPayments interface {
		PaidAtCheckout(ctx context.Context, invoiceID string) (bool, error)
	}
	// reminderBook keeps the payment reminders sent (application/invoices).
	reminderBook interface {
		Reminders(ctx context.Context, invoiceID string) ([]invoices.Reminder, error)
		RecordReminder(ctx context.Context, r *invoices.Reminder) error
	}
)

type Deps struct {
	DB        *gorm.DB
	Invoices  invoiceReader
	Quotes    quoteReader
	Orders    orderReader
	Catalog   catalogReader
	VATCodes  vatCodeLister
	Customers customerReader
	Company   companyReader
	Shop      shopReader
	Layouts   layoutLister
	// Senders are the shop's sender identities; nil sends everything as
	// the company profile.
	Senders senderReader
	// Fields are the shop's custom fields a document prints; nil prints
	// none.
	Fields fieldPrinter
	// Workflows give invoices their payment text; nil prints the
	// standard workflow's.
	Workflows workflowLister
	// Numbers give a draft's payment text the number it would be issued
	// with; nil reads every series as not started.
	Numbers numberPeeker
	// Reminders keeps the payment reminders sent.
	Reminders reminderBook
	// PaidAtCheckout keeps reminders from invoices whose order the
	// customer paid at checkout; nil reminds every overdue invoice.
	PaidAtCheckout checkoutPayments
	// Sends keeps how invoices were sent.
	Sends sendBook
	// QuoteSends keeps how quotes were sent; nil sends none.
	QuoteSends docsend.Repository
	// OrderSends keeps how order confirmations were sent; nil sends none.
	OrderSends docsend.Repository
	// QuoteOnline keeps quotes' online answering; nil answers none.
	QuoteOnline quotes.OnlineRepository
	// Notifier tells the shop a quote was answered.
	Notifier notifier
	// QuoteOrders makes a sales order of an accepted quote when its
	// workflow says so.
	QuoteOrders quoteOrderer
	// OnlineURL is the address customers open quotes at (the frontend's);
	// a link is OnlineURL/q/{token}.
	OnlineURL string
	// EInvoice writes an invoice's UBL file.
	EInvoice EInvoicer
	Renderer Renderer
	// Mailer sends as the shop (its own email connection, else the
	// platform's).
	Mailer messaging.Client
	// History saves the emails that are not a document's own sends
	// (payment reminders, signed quotes) in the shop's sent-message
	// history before they go; nil saves nothing.
	History sentMessageKeeper
	// Receipts gives every email its Message-ID and asks for a read
	// receipt where the kind and the shop's settings say so
	// (application/messagecenter.ReadReceiptStamper); nil gives the
	// Message-ID only.
	Receipts receiptStamper
	Outbox   eventrecord.Enqueuer
	// EmailLook is the shop's look in its emails (#387): the quote
	// email's button wears its colour. nil: the built-in look.
	EmailLook emailLookReader
	// Emails writes the emails sent with an invoice, a credit note or a
	// reminder from the shop's Message Center templates (#409); nil sends
	// the workflow's plain text, as before.
	Emails documentEmailer
	// Now is the time; nil is the clock's.
	Now func() time.Time
}

// fieldPrinter reads the custom fields a document prints, in lang.
type fieldPrinter interface {
	Printed(ctx context.Context, entity customfields.Entity, id, lang string) ([]documents.Field, error)
}

// withFields adds the custom fields the document of kind entity and id
// prints.
func (s *Service) withFields(ctx context.Context, d *documents.Document, entity customfields.Entity, id string) error {
	if s.d.Fields == nil {
		return nil
	}
	fields, err := s.d.Fields.Printed(ctx, entity, id, d.Language)
	if err != nil {
		return err
	}
	d.Fields = fields
	return nil
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// WithQuoteOrders is the service making sales orders of accepted quotes
// with o (a quote's workflow decides whether it does).
func (s *Service) WithQuoteOrders(o quoteOrderer) *Service {
	d := s.d
	d.QuoteOrders = o
	return &Service{d: d}
}

// File is a rendered document.
type File struct {
	Name string
	Data []byte
}

// SendInput is the email a document goes out with; Message is plain text.
type SendInput struct {
	To      string
	Subject string
	Message string
}

func (s *Service) InvoicePDF(ctx context.Context, id string) (*File, error) {
	d, err := s.invoiceDocument(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("invoicePDF: %w", err)
	}
	return s.render(ctx, d)
}

func (s *Service) QuotePDF(ctx context.Context, id string) (*File, error) {
	d, err := s.quoteDocument(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("quotePDF: %w", err)
	}
	return s.render(ctx, d)
}

// OrderPDF is the sales order's confirmation, in its layout and the customer's language (else the shop's).
func (s *Service) OrderPDF(ctx context.Context, id string) (*File, error) {
	d, err := s.orderDocument(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("orderPDF: %w", err)
	}
	return s.render(ctx, d)
}

func (s *Service) orderDocument(ctx context.Context, id string) (documents.Document, error) {
	res, err := s.d.Orders.Execute(ctx, id)
	if err != nil {
		return documents.Document{}, err
	}
	shop, err := s.d.Shop.Execute(ctx)
	if err != nil {
		return documents.Document{}, err
	}
	lang := string(shop.Language)
	var workflowID *string
	firstName := ""
	if res.SalesOrder.CustomerID != nil {
		if c, err := s.d.Customers.Execute(ctx, *res.SalesOrder.CustomerID); err == nil {
			if c.Invoicing.Language != "" {
				lang = c.Invoicing.Language
			}
			workflowID, firstName = c.Invoicing.WorkflowID, strings.TrimSpace(c.FirstName)
		}
	}
	w, err := s.workflow(ctx, workflowID)
	if err != nil {
		return documents.Document{}, err
	}
	senderID := senders.Resolve(res.SalesOrder.SenderIdentityID, false, w.SenderIdentityID)
	sender, err := s.senderAs(ctx, senderID)
	if err != nil {
		return documents.Document{}, err
	}
	codes, err := s.d.VATCodes.Execute(ctx)
	if err != nil {
		return documents.Document{}, err
	}
	var rates []int
	for _, c := range codes {
		rates = append(rates, c.RateBasisPoints)
	}
	d := documents.FromOrder(res.SalesOrder, append(append([]omsDomain.SalesOrderLineItem{}, res.LineItems...), res.ChargeLines...), rates, lang, sender)
	d.SenderIdentityID = senderID
	d.OrderNumber, d.CustomerFirstName = res.SalesOrder.DisplayNumber(), firstName
	if d.CustomerFirstName == "" {
		d.CustomerFirstName = strings.TrimSpace(res.SalesOrder.Billing.FirstName)
	}
	if err := s.withFields(ctx, &d, customfields.SalesOrder, id); err != nil {
		return documents.Document{}, err
	}
	return d, nil
}

// SendQuote emails a final quote with its PDF.
func (s *Service) SendQuote(ctx context.Context, id string, in SendInput) error {
	msg, err := checkSend(in)
	if err != nil {
		return fmt.Errorf("sendQuote: %w", err)
	}
	d, err := s.quoteDocument(ctx, id)
	if err != nil {
		return fmt.Errorf("sendQuote: %w", err)
	}
	if d.Draft {
		return fmt.Errorf("sendQuote: %w", quotes.ErrQuoteIsDraft)
	}
	if err := s.send(ctx, d, msg, keptAs{}); err != nil {
		return fmt.Errorf("sendQuote: %w", err)
	}
	return s.record(ctx, events.QuoteSent, id, d.Number)
}

// Preview draws a sample document of kind k from the shop in a layout
// being edited.
func (s *Service) Preview(ctx context.Context, k layouts.Kind, in layouts.Input) (*File, error) {
	d, l, err := s.previewSample(ctx, k, in)
	if err != nil {
		return nil, fmt.Errorf("previewLayout: %w", err)
	}
	data, err := s.d.Renderer.Render(d, *l)
	if err != nil {
		return nil, fmt.Errorf("previewLayout: %w", err)
	}
	return &File{Name: s.d.Renderer.Filename(d), Data: data}, nil
}

// PreviewImage is Preview's first page as a PNG, which every browser
// shows (a PDF in a frame is not shown everywhere).
func (s *Service) PreviewImage(ctx context.Context, k layouts.Kind, in layouts.Input) (*File, error) {
	d, l, err := s.previewSample(ctx, k, in)
	if err != nil {
		return nil, fmt.Errorf("previewLayoutImage: %w", err)
	}
	data, err := s.d.Renderer.RenderPNG(d, *l)
	if err != nil {
		return nil, fmt.Errorf("previewLayoutImage: %w", err)
	}
	return &File{Name: "preview.png", Data: data}, nil
}

// previewSample is the layout being edited and a sample document of its
// kind from the shop in it.
func (s *Service) previewSample(ctx context.Context, k layouts.Kind, in layouts.Input) (documents.Document, *layouts.Layout, error) {
	l, err := layouts.New(tenant.IDFromContext(ctx), k, "Preview", in, time.Now())
	if err != nil {
		return documents.Document{}, nil, err
	}
	company, err := s.d.Company.Execute(ctx)
	if err != nil {
		return documents.Document{}, nil, err
	}
	shop, err := s.d.Shop.Execute(ctx)
	if err != nil {
		return documents.Document{}, nil, err
	}
	d := sample(k, documents.SenderFrom(*company), string(shop.Language), shop.DefaultCurrency)
	if d.Payable {
		w, err := s.workflow(ctx, nil)
		if err != nil {
			return documents.Document{}, nil, err
		}
		d.PaymentText = documents.FillPaymentText(d, w.PaymentText(d.Language))
	}
	return d, l, nil
}

func (s *Service) invoiceDocument(ctx context.Context, id string) (documents.Document, error) {
	inv, err := s.d.Invoices.Get(ctx, id)
	if err != nil {
		return documents.Document{}, err
	}
	if inv.External {
		// Its own paper is the original, made elsewhere.
		return documents.Document{}, invoices.ErrExternalNotHere
	}
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return documents.Document{}, err
	}
	d, err := s.invoiceAsPrinted(ctx, *inv, w)
	if err != nil {
		return documents.Document{}, err
	}
	s.withOrderDiscount(ctx, &d, *inv)
	if _, err := s.withPaymentText(ctx, &d, *inv, w); err != nil {
		return documents.Document{}, err
	}
	if err := s.withFields(ctx, &d, customfields.Invoice, id); err != nil {
		return documents.Document{}, err
	}
	return d, nil
}

func (s *Service) quoteDocument(ctx context.Context, id string) (documents.Document, error) {
	q, err := s.d.Quotes.Execute(ctx, id)
	if err != nil {
		return documents.Document{}, err
	}
	w, err := s.quoteWorkflow(ctx, q)
	if err != nil {
		return documents.Document{}, err
	}
	senderID := senders.Resolve(q.SenderIdentityID, !q.IsDraft(), w.SenderIdentityID)
	sender, err := s.senderAs(ctx, senderID)
	if err != nil {
		return documents.Document{}, err
	}
	lines, err := s.quoteLines(ctx, q)
	if err != nil {
		return documents.Document{}, err
	}
	shop, err := s.d.Shop.Execute(ctx)
	if err != nil {
		return documents.Document{}, err
	}
	lang := string(shop.Language)
	var to documents.Party
	email, firstName := "", ""
	if q.Customer != nil {
		c, err := s.d.Customers.Execute(ctx, q.Customer.ID)
		if err != nil {
			return documents.Document{}, err
		}
		to = recipient(*c)
		firstName = strings.TrimSpace(c.FirstName)
		if c.Invoicing.Language != "" {
			lang = c.Invoicing.Language
		}
		email = strings.TrimSpace(c.Billing.Email)
		if email == "" {
			email = strings.TrimSpace(c.Email)
		}
	}
	d := documents.FromQuote(*q, lines, to, lang, sender)
	d.RecipientEmail, d.SenderIdentityID, d.CustomerFirstName = email, senderID, firstName
	if err := s.withFields(ctx, &d, customfields.Quote, id); err != nil {
		return documents.Document{}, err
	}
	if q.Answer == quotes.Accepted {
		o, err := s.quoteOnline(ctx, id)
		if err != nil {
			return documents.Document{}, err
		}
		// Signatures lists the shop's first, when it signed.
		for i, sig := range o.Signatures() {
			d.Signatures = append(d.Signatures, documents.Signature{Name: sig.Name, Email: sig.Email, Image: sig.Image,
				IP: sig.IP, UserAgent: sig.UserAgent, SignedAt: sig.SignedAt, Shop: i == 0 && o.Shop != nil})
		}
	}
	return d, nil
}

// quoteLines names each product line from the catalog, at its own VAT
// code's rate or else its product's; a free line keeps its own description
// and VAT code.
func (s *Service) quoteLines(ctx context.Context, q *quotes.Quote) ([]documents.Line, error) {
	var productIDs []string
	for _, l := range q.Lines {
		if !l.IsFree() {
			productIDs = append(productIDs, l.ProductID)
		}
	}
	rows := map[string]apppms.PriceListRow{}
	if len(productIDs) > 0 {
		res, err := s.d.Catalog.Execute(ctx, apppms.ListPriceListInput{ProductIDs: productIDs, PerPage: quotes.MaxLines})
		if err != nil {
			return nil, err
		}
		for _, r := range res.Rows {
			rows[r.SKUID] = r
		}
	}
	codes, err := s.d.VATCodes.Execute(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]documents.Line, 0, len(q.Lines))
	for _, l := range q.Lines {
		line := documents.Line{QuantityMilli: l.Quantity * 1000, UnitPriceMinor: l.UnitPriceMinorUnits}
		if l.IsFree() {
			line.Description, line.VATRateBasisPoints = l.Description, l.VATRate(codes, 0)
		} else if row, ok := rows[l.SKUID]; ok {
			line.Description, line.VATRateBasisPoints = productName(row), l.VATRate(codes, int(row.TaxRateBasisPoints))
		} else {
			line.Description = l.SKUID
		}
		out = append(out, line)
	}
	return out, nil
}

func productName(r apppms.PriceListRow) string {
	if r.VariantName != "" && r.VariantName != r.ProductName {
		return r.ProductName + " — " + r.VariantName
	}
	return r.ProductName
}

func recipient(c customersDomain.Customer) documents.Party {
	b := c.Billing
	person := strings.TrimSpace(b.FirstName + " " + b.LastName)
	name, lines := c.DisplayName(), []string{}
	if b.Company != "" {
		name = b.Company
		if c.Invoicing.Attention != "" {
			person = c.Invoicing.Attention
		}
		if person != "" {
			lines = append(lines, person)
		}
	}
	for _, v := range []string{b.Address1, b.Address2, strings.TrimSpace(b.Postcode + " " + b.City), b.Country} {
		if v = strings.TrimSpace(v); v != "" {
			lines = append(lines, v)
		}
	}
	return documents.Party{Name: name, Lines: lines}
}

// senderAs is the shop as printed when it sends as sender identity id;
// nil is the company profile.
func (s *Service) senderAs(ctx context.Context, id *string) (documents.Sender, error) {
	p, identity, err := s.companyAs(ctx, id)
	if err != nil {
		return documents.Sender{}, err
	}
	return documents.SenderAs(p, identity), nil
}

// companyAs is the company profile with sender identity id's details
// over it (as the e-invoice names the seller), and the identity; nil id
// is the company profile alone.
func (s *Service) companyAs(ctx context.Context, id *string) (settingsDomain.CompanyProfile, *senders.Identity, error) {
	p, err := s.d.Company.Execute(ctx)
	if err != nil {
		return settingsDomain.CompanyProfile{}, nil, err
	}
	if id == nil || *id == "" || s.d.Senders == nil {
		return *p, nil, nil
	}
	identity, err := s.d.Senders.Get(ctx, *id)
	if err != nil {
		return settingsDomain.CompanyProfile{}, nil, err
	}
	return identity.Over(*p), identity, nil
}

// withOrderDiscount notes under an invoice made from an order the order's
// discount, which its lines' prices are already after, and gives the
// document the order's number and the customer's first name for its
// email (#409) -- a credit note those of the invoice it credits. Best-
// effort: an order that cannot be read leaves them out. Not inside a
// transaction (the order is read in its own).
func (s *Service) withOrderDiscount(ctx context.Context, d *documents.Document, inv invoices.Invoice) {
	d.CustomerFirstName = s.customerFirstName(ctx, inv)
	orderID := s.orderOf(ctx, inv)
	if orderID == "" || s.d.Orders == nil {
		return
	}
	res, err := s.d.Orders.Execute(ctx, orderID)
	if err != nil {
		return
	}
	if inv.SalesOrderID != nil {
		d.Discount = res.SalesOrder.DiscountTotalMinorUnits
	}
	d.OrderNumber = res.SalesOrder.DisplayNumber()
	if first := strings.TrimSpace(res.SalesOrder.Billing.FirstName); first != "" {
		d.CustomerFirstName = first
	}
}

// orderOf is the order an invoice is of: its own, or for a credit note
// without one the order of the invoice it credits; "" for none.
func (s *Service) orderOf(ctx context.Context, inv invoices.Invoice) string {
	if inv.SalesOrderID != nil {
		return *inv.SalesOrderID
	}
	if inv.CreditsInvoiceID == nil {
		return ""
	}
	credited, err := s.d.Invoices.Get(ctx, *inv.CreditsInvoiceID)
	if err != nil || credited.SalesOrderID == nil {
		return ""
	}
	return *credited.SalesOrderID
}

// customerFirstName is the first name of the invoice's customer, "" for
// none (a company, a walk-in customer, or one that cannot be read).
func (s *Service) customerFirstName(ctx context.Context, inv invoices.Invoice) string {
	if inv.CustomerID == nil || s.d.Customers == nil {
		return ""
	}
	c, err := s.d.Customers.Execute(ctx, *inv.CustomerID)
	if err != nil || c == nil {
		return ""
	}
	return strings.TrimSpace(c.FirstName)
}

// invoiceAsPrinted is an invoice as printed, from the sender identity it
// goes out as: its own, else (a draft) its workflow w's.
func (s *Service) invoiceAsPrinted(ctx context.Context, inv invoices.Invoice, w workflows.Workflow) (documents.Document, error) {
	senderID := senders.Resolve(inv.SenderIdentityID, inv.SenderFixed(), w.SenderIdentityID)
	sender, err := s.senderAs(ctx, senderID)
	if err != nil {
		return documents.Document{}, err
	}
	d := documents.FromInvoice(inv, sender)
	d.SenderIdentityID = senderID
	return d, nil
}

// fromSender has the email go out as the document's sender: its name,
// its address where the connection may send from it (else as Reply-To),
// and where answers go.
func fromSender(msg messaging.Message, sender documents.Sender) messaging.Message {
	msg.FromName, msg.FromAddress, msg.ReplyTo = sender.Name, sender.Email, sender.ReplyTo
	return msg
}

// layoutKind is the type whose layout a document prints in; a credit note
// prints as an invoice.
func layoutKind(k documents.Kind) layouts.Kind {
	switch k {
	case documents.KindQuote:
		return layouts.KindQuote
	case documents.KindOrder:
		return layouts.KindOrder
	}
	return layouts.KindInvoice
}

func (s *Service) render(ctx context.Context, d documents.Document) (*File, error) {
	all, err := s.d.Layouts.List(ctx)
	if err != nil {
		return nil, err
	}
	l := layouts.Choose(all, d.LayoutID, layoutKind(d.Kind))
	if d.Sender.Logo != nil {
		// A sender identity's own logo prints in its layout's place.
		l.Logo = &layouts.Logo{ContentType: d.Sender.Logo.ContentType, Data: d.Sender.Logo.Data}
	}
	data, err := s.d.Renderer.Render(d, l)
	if err != nil {
		return nil, err
	}
	return &File{Name: s.d.Renderer.Filename(d), Data: data}, nil
}

func (s *Service) send(ctx context.Context, d documents.Document, msg messaging.Message, kept keptAs) error {
	f, err := s.render(ctx, d)
	if err != nil {
		return err
	}
	msg.Attachments = []messaging.Attachment{{Filename: f.Name, ContentType: "application/pdf", Data: f.Data}}
	return s.mailKept(ctx, fromSender(msg, d.Sender), kept)
}

// sentMessageKeeper saves a message in the shop's sent-message history
// before it goes (application/messagecenter.RecordSentEmailUseCase.Keep):
// one it cannot save is not sent.
type sentMessageKeeper interface {
	Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error
}

// keptAs is how an email is kept in the sent-message history: what sent
// it, what it is about and -- for one sent by itself -- the key that has
// it sent once. No source keeps nothing (a document's own send).
type keptAs struct {
	source                   mcDomain.SentEmailSource
	salesOrderID, customerID string
	dedupeKey                string
}

// receiptStamper readies an email of source before it goes (see Deps
// .Receipts).
type receiptStamper interface {
	Stamp(ctx context.Context, client messaging.Client, source mcDomain.SentEmailSource, toCustomer bool, msg messaging.Message) messaging.Message
}

// stamp gives msg, an email of source to the document's customer, its
// Message-ID and asks for a read receipt where that is asked.
func (s *Service) stamp(ctx context.Context, source mcDomain.SentEmailSource, msg messaging.Message) messaging.Message {
	if s.d.Receipts != nil {
		return s.d.Receipts.Stamp(ctx, s.d.Mailer, source, true, msg)
	}
	from, err := messaging.SenderAddressOf(ctx, s.d.Mailer)
	if err != nil {
		log.Printf("documents: %s email: the sender's address is not known: %v", source, err)
	}
	return messaging.WithMessageID(from, msg)
}

// mailEach sends msg, a document's own email of source, to each address
// as an email of its own and returns their Message-IDs, in order, up to
// the one that failed.
func (s *Service) mailEach(ctx context.Context, source mcDomain.SentEmailSource, msg messaging.Message, to []string) ([]string, error) {
	ids := make([]string, 0, len(to))
	for _, addr := range to {
		m := msg
		m.To = addr
		m = s.stamp(ctx, source, m)
		ids = append(ids, m.MessageID)
		if err := s.d.Mailer.Send(ctx, m); err != nil {
			return ids, err
		}
	}
	return ids, nil
}

// mailKept sends msg, saved in the history first as kept says. The PDF
// it carries is the document's own and not copied.
func (s *Service) mailKept(ctx context.Context, msg messaging.Message, kept keptAs) error {
	msg = s.stamp(ctx, kept.source, msg)
	send := func(ctx context.Context) error { return s.d.Mailer.Send(ctx, msg) }
	if s.d.History == nil || kept.source == "" {
		return send(ctx)
	}
	return s.d.History.Keep(ctx, mcDomain.SentEmail{
		Source: kept.source, Channel: messaging.ChannelEmail, Recipient: msg.To, Subject: msg.Subject, HTMLBody: msg.HTMLBody,
		SalesOrderID: kept.salesOrderID, CustomerID: kept.customerID, DedupeKey: kept.dedupeKey, MessageID: msg.MessageID,
	}, send)
}

func deref(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

func (s *Service) record(ctx context.Context, action events.ActionType, id, number string) error {
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		return eventrecord.Record(ctx, s.d.Outbox, action, id, eventrecord.Data{"number": number})
	})
	if err != nil {
		return fmt.Errorf("sent, not recorded: %w", err)
	}
	return nil
}

// checkSend checks the email and turns the plain-text message into the
// HTML body: escaped, paragraphs kept.
func checkSend(in SendInput) (messaging.Message, error) {
	to := strings.TrimSpace(in.To)
	addr, err := mail.ParseAddress(to)
	switch {
	case err != nil || addr.Address != to:
		return messaging.Message{}, ErrInvalidRecipient
	case strings.TrimSpace(in.Subject) == "":
		return messaging.Message{}, ErrSubjectRequired
	case utf8.RuneCountInString(in.Message) > maxMessage:
		return messaging.Message{}, ErrMessageTooLong
	}
	return messaging.Message{Channel: messaging.ChannelEmail, To: to, Subject: strings.TrimSpace(in.Subject), HTMLBody: messaging.TextHTML(in.Message)}, nil
}
