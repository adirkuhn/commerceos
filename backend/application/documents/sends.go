package documents

//events:delegated application/invoices Service.RecordSend records invoices.invoice.sent
//events:delegated application/invoices Service.RecordSend records invoices.invoice.send_scheduled
//events:delegated application/invoices Service.FinishSend records invoices.invoice.send_cancelled
//events:delegated application/invoices Service.FinishSend records invoices.invoice.send_failed

import (
	"context"
	"fmt"
	"log"
	"path"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type (
	// sendBook keeps how invoices were sent (application/invoices).
	sendBook interface {
		Sends(ctx context.Context, invoiceID string) ([]invoices.Send, error)
		Send(ctx context.Context, invoiceID, id string) (*invoices.Send, error)
		// RecordSend keeps a new send before its email goes; when its
		// idempotency key was used before, it keeps nothing and returns
		// that first send.
		RecordSend(ctx context.Context, s *invoices.Send) (*invoices.Send, error)
		// ClaimSend takes a planned email that is due for sending; nil
		// when it is no longer waiting.
		ClaimSend(ctx context.Context, invoiceID, id string, now time.Time) (*invoices.Send, error)
		FinishSend(ctx context.Context, s *invoices.Send) error
	}
	// EInvoicer writes an issued invoice as a file the customer's software
	// reads by itself (infrastructure/einvoice/ubl).
	EInvoicer interface {
		Write(inv invoices.Invoice, seller settings.CompanyProfile, codes []vat.Code, pdf *File) (*File, error)
	}
)

// InvoiceEmail is what the send form starts from: the address the invoice
// is billed to, and its email in the invoice's language -- the workflow's
// own text, else the Message Center's template (TemplateKey) -- with the
// values its placeholders stand for.
type InvoiceEmail struct {
	To       []string
	Subject  string
	Body     string
	Language string
	Values   map[workflows.Placeholder]string
	Workflow workflows.Workflow
	// TemplateKey is the Message Center template the text is from
	// (#409), "" when it is the workflow's own.
	TemplateKey string
}

// nothingToPay reports an invoice with nothing left to pay: it is emailed
// with its workflow's paid texts.
func nothingToPay(d documents.Document) bool { return d.Payable && d.Unpaid <= 0 }

// InvoiceEmail is the email an invoice is sent with unless changed: its
// workflow's paid texts when nothing is left to pay, else the ones asking
// to pay.
func (s *Service) InvoiceEmail(ctx context.Context, id string) (*InvoiceEmail, error) {
	inv, d, w, err := s.issuedInvoice(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("invoiceEmail: %w", err)
	}
	var to []string
	if e := strings.TrimSpace(inv.BillTo.Email); e != "" {
		to = []string{e}
	}
	paid := nothingToPay(d)
	subject, body, template, err := s.invoiceText(ctx, d, w, paid)
	if err != nil {
		return nil, fmt.Errorf("invoiceEmail: %w", err)
	}
	out := &InvoiceEmail{To: to, Subject: subject, Body: body, Language: d.Language, Values: documents.PaymentValues(d), Workflow: w}
	if template {
		out.TemplateKey = emailKey(d, paid)
	}
	return out, nil
}

// SendIssued sends an issued invoice (or credit note): emails it now,
// plans the email for later, or records that the shop sent it itself.
// The subject and message may name the workflow's placeholders; they are
// filled in when the email goes out.
//
// The send is kept before its email goes, so a repeat of the same action
// (its idempotency key) gets this send back instead of a second email.
func (s *Service) SendIssued(ctx context.Context, id string, in invoices.SendRequest) (*invoices.Send, error) {
	inv, d, w, err := s.issuedInvoice(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("sendInvoice: %w", err)
	}
	snd, err := invoices.NewSend(inv.ID, in, tenant.UserIDFromContext(ctx), s.now())
	if err != nil {
		return nil, fmt.Errorf("sendInvoice: %w", err)
	}
	prev, err := s.d.Sends.RecordSend(ctx, snd)
	if err != nil {
		return nil, fmt.Errorf("sendInvoice: %w", err)
	}
	if prev != nil {
		return prev, nil
	}
	if snd.Sending() {
		if err := s.finishInvoiceEmail(ctx, snd, s.emailInvoice(ctx, *inv, d, w, snd)); err != nil {
			return nil, fmt.Errorf("sendInvoice: %w", err)
		}
	}
	return snd, nil
}

// SendPlanned emails a planned send of an invoice once its time has come
// (the scheduler's run). The send is claimed first, so it goes once even
// when two runs, a cancel or a "send now" meet; a send no longer
// waiting, or not due yet, is left alone.
func (s *Service) SendPlanned(ctx context.Context, invoiceID, sendID string) error {
	snd, err := s.d.Sends.ClaimSend(ctx, invoiceID, sendID, s.now())
	if err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	if snd == nil {
		return nil
	}
	inv, d, w, err := s.issuedInvoice(ctx, invoiceID)
	if err == nil {
		if err = s.asNow(ctx, snd, w, d); err == nil {
			err = s.emailInvoice(ctx, *inv, d, w, snd)
		}
	}
	if err := s.finishInvoiceEmail(ctx, snd, err); err != nil {
		return fmt.Errorf("sendPlanned: %w", err)
	}
	return nil
}

// asNow gives a planned email whose text is still the one offered when it
// was planned (the workflow's or the Message Center's), the text for the
// invoice as it is now: paid since, it goes with the paid text (and back).
// A text the shop wrote goes as written.
func (s *Service) asNow(ctx context.Context, snd *invoices.Send, w workflows.Workflow, d documents.Document) error {
	paid := nothingToPay(d)
	subject, body, _, err := s.invoiceText(ctx, d, w, !paid)
	if err != nil {
		return err
	}
	if snd.Subject == strings.TrimSpace(subject) && snd.Body == strings.TrimSpace(body) {
		if snd.Subject, snd.Body, _, err = s.invoiceText(ctx, d, w, paid); err != nil {
			return err
		}
		snd.Subject, snd.Body = strings.TrimSpace(snd.Subject), strings.TrimSpace(snd.Body)
	}
	return nil
}

// finishInvoiceEmail records how a claimed email ended: failed (sent is
// the email's error, returned) or sent. When an email went but could not
// be recorded, the send stays claimed -- shown as unknown, never sent
// again by itself -- rather than reported failed and sent twice.
func (s *Service) finishInvoiceEmail(ctx context.Context, snd *invoices.Send, sent error) error {
	if sent != nil {
		snd.MarkFailed(s.now(), sent)
		if err := s.d.Sends.FinishSend(ctx, snd); err != nil {
			log.Printf("invoice send %s: failed, not recorded: %v", snd.ID, err)
		}
		return sent
	}
	snd.MarkSent(s.now())
	if err := s.d.Sends.FinishSend(ctx, snd); err != nil {
		log.Printf("invoice send %s: sent, not recorded: %v", snd.ID, err)
		snd.SentAt = nil
	}
	return nil
}

// CancelSend stops a planned email of an invoice from going out.
func (s *Service) CancelSend(ctx context.Context, invoiceID, sendID string) (*invoices.Send, error) {
	snd, err := s.d.Sends.Send(ctx, invoiceID, sendID)
	if err != nil {
		return nil, fmt.Errorf("cancelSend: %w", err)
	}
	if err := snd.Cancel(s.now()); err != nil {
		return nil, fmt.Errorf("cancelSend: %w", err)
	}
	if err := s.d.Sends.FinishSend(ctx, snd); err != nil {
		return nil, fmt.Errorf("cancelSend: %w", err)
	}
	return snd, nil
}

// InvoiceSends is how an invoice was (or will be) sent, oldest first.
func (s *Service) InvoiceSends(ctx context.Context, id string) ([]invoices.Send, error) {
	out, err := s.d.Sends.Sends(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("invoiceSends: %w", err)
	}
	return out, nil
}

// InvoiceUBL is an issued invoice as a UBL file, its PDF inside.
func (s *Service) InvoiceUBL(ctx context.Context, id string) (*File, error) {
	inv, d, _, err := s.issuedInvoice(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("invoiceUBL: %w", err)
	}
	f, err := s.ubl(ctx, *inv, d)
	if err != nil {
		return nil, fmt.Errorf("invoiceUBL: %w", err)
	}
	return f, nil
}

func (s *Service) ubl(ctx context.Context, inv invoices.Invoice, d documents.Document) (*File, error) {
	pdf, err := s.render(ctx, d)
	if err != nil {
		return nil, err
	}
	// The e-invoice names the seller as the invoice went out.
	company, _, err := s.companyAs(ctx, d.SenderIdentityID)
	if err != nil {
		return nil, err
	}
	codes, err := s.d.VATCodes.Execute(ctx)
	if err != nil {
		return nil, err
	}
	f, err := s.d.EInvoice.Write(inv, company, codes, pdf)
	if err != nil {
		return nil, err
	}
	// Named as its PDF ("Acme BV - 2026-3153.xml"), so the two files of an
	// invoice go together.
	f.Name = strings.TrimSuffix(pdf.Name, path.Ext(pdf.Name)) + ".xml"
	return f, nil
}

// issuedInvoice is an invoice that can be sent, as printed, with its
// workflow.
func (s *Service) issuedInvoice(ctx context.Context, id string) (*invoices.Invoice, documents.Document, workflows.Workflow, error) {
	inv, err := s.d.Invoices.Get(ctx, id)
	if err != nil {
		return nil, documents.Document{}, workflows.Workflow{}, err
	}
	if err := inv.CanSend(); err != nil {
		return nil, documents.Document{}, workflows.Workflow{}, err
	}
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return nil, documents.Document{}, workflows.Workflow{}, err
	}
	d, err := s.invoiceAsPrinted(ctx, *inv, w)
	if err != nil {
		return nil, documents.Document{}, workflows.Workflow{}, err
	}
	s.withOrderDiscount(ctx, &d, *inv)
	if _, err := s.withPaymentText(ctx, &d, *inv, w); err != nil {
		return nil, documents.Document{}, workflows.Workflow{}, err
	}
	return inv, d, w, nil
}

// emailInvoice emails the invoice to each address of snd with its PDF
// (and UBL file), the subject and message filled in with its values;
// snd keeps them as they went out.
func (s *Service) emailInvoice(ctx context.Context, inv invoices.Invoice, d documents.Document, w workflows.Workflow, snd *invoices.Send) error {
	values := documents.PaymentValues(d)
	to, attachUBL := snd.Recipients, snd.AttachUBL
	subject, body := workflows.Fill(snd.Subject, values), workflows.Fill(snd.Body, values)
	msg, err := checkSend(SendInput{To: firstOr(to), Subject: subject, Message: body})
	if err != nil {
		return err
	}
	if msg, err = s.invoiceMessage(ctx, d, w, msg, snd.Subject, snd.Body, subject, body); err != nil {
		return err
	}
	snd.AsSent(msg.Subject, body)
	pdf, err := s.render(ctx, d)
	if err != nil {
		return err
	}
	msg.Attachments = []messaging.Attachment{{Filename: pdf.Name, ContentType: "application/pdf", Data: pdf.Data}}
	if attachUBL {
		f, err := s.ubl(ctx, inv, d)
		if err != nil {
			return err
		}
		msg.Attachments = append(msg.Attachments, messaging.Attachment{Filename: f.Name, ContentType: "application/xml", Data: f.Data})
	}
	snd.MessageIDs, err = s.mailEach(ctx, mcDomain.SentEmailSourceInvoice, fromSender(msg, d.Sender), to)
	return err
}

func firstOr(to []string) string {
	if len(to) == 0 {
		return ""
	}
	return to[0]
}
