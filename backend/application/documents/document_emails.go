package documents

import (
	"context"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// documentEmailer writes the emails sent with a document from the shop's
// Message Center templates (application/messagecenter
// ComposeDocumentEmailUseCase, #409).
type documentEmailer interface {
	// Template is document email key in lang with values.
	Template(ctx context.Context, key string, lang locale.Locale, values map[string]any) (*mcDomain.DocumentEmail, error)
	// Written is a text written by hand in the shop's frame.
	Written(ctx context.Context, subject, message string) (*mcDomain.DocumentEmail, error)
}

// emailKey is the Message Center email an invoice goes with: a credit
// note's, the paid one when nothing is left to pay, else the one asking
// to pay.
func emailKey(d documents.Document, paid bool) string {
	switch {
	case d.Kind == documents.KindCreditNote:
		return mcDomain.DefaultCreditNote
	case paid:
		return mcDomain.DefaultInvoicePaid
	}
	return mcDomain.DefaultInvoiceDue
}

// invoiceText is the subject and message an invoice is emailed with unless
// changed (paid or not), with the workflow's placeholders in them: the
// workflow's own text in the invoice's language when it wrote one, else
// the Message Center's template (template true).
func (s *Service) invoiceText(ctx context.Context, d documents.Document, w workflows.Workflow, paid bool) (subject, body string, template bool, err error) {
	own := false
	if d.Kind != documents.KindCreditNote { // a workflow has no credit note texts
		subject, body, own = w.OwnEmailFor(d.Language, paid)
	}
	switch {
	case own:
		return subject, body, false, nil
	case s.d.Emails == nil:
		subject, body = w.EmailFor(d.Language, paid)
		return subject, body, false, nil
	}
	e, err := s.d.Emails.Template(ctx, emailKey(d, paid), locale.Locale(d.Language), documents.EmailPlaceholders(d))
	if err != nil {
		return "", "", false, err
	}
	return e.Subject, e.Text, true, nil
}

// InvoiceEmailText is the email inv offers in workflow w, paid or not, its
// placeholders unfilled (invoiceText): what a planned send of it says
// unless the shop changed it, so moving it to another workflow can give
// it the new one's.
func (s *Service) InvoiceEmailText(ctx context.Context, inv invoices.Invoice, w workflows.Workflow, paid bool) (invoices.EmailText, error) {
	d, err := s.invoiceAsPrinted(ctx, inv, w)
	if err != nil {
		return invoices.EmailText{}, fmt.Errorf("invoiceEmailText: %w", err)
	}
	s.withOrderDiscount(ctx, &d, inv)
	subject, body, _, err := s.invoiceText(ctx, d, w, paid)
	if err != nil {
		return invoices.EmailText{}, fmt.Errorf("invoiceEmailText: %w", err)
	}
	return invoices.EmailText{Subject: subject, Body: body}, nil
}

// invoiceMessage is the email an invoice goes out as, its texts as sent
// (snd's, the placeholders filled in): the Message Center template in the
// shop's look when snd still says what the template says, else what snd
// says, written in the shop's frame. Without Emails, the text as before.
func (s *Service) invoiceMessage(ctx context.Context, d documents.Document, w workflows.Workflow, msg messaging.Message, sentSubject, sentBody, subject, body string) (messaging.Message, error) {
	if s.d.Emails == nil {
		return msg, nil
	}
	paid := nothingToPay(d)
	tSubject, tBody, template, err := s.invoiceText(ctx, d, w, paid)
	if err != nil {
		return msg, err
	}
	var e *mcDomain.DocumentEmail
	if template && strings.TrimSpace(tSubject) == sentSubject && strings.TrimSpace(tBody) == sentBody {
		e, err = s.d.Emails.Template(ctx, emailKey(d, paid), locale.Locale(d.Language), documents.EmailValues(d))
	} else {
		e, err = s.d.Emails.Written(ctx, subject, body)
	}
	if err != nil {
		return msg, err
	}
	msg.Subject, msg.HTMLBody, msg.Body = e.Subject, e.HTML, e.Text
	return msg, nil
}
