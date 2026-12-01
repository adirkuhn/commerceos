package documents

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Payment is how an invoice asks to be paid, as printed under it.
type Payment struct {
	// Text is its workflow's payment text with the invoice's values.
	Text string
	// Reference is what to mention when paying; "" for a draft.
	Reference string
	// Workflow is the workflow it follows; its ID is "" for the
	// standard workflow of a shop that stored none.
	Workflow workflows.Workflow
}

// InvoicePayment is the payment text under an invoice, as on its PDF. An
// external invoice has none here; a credit note asks for nothing (Text
// "").
func (s *Service) InvoicePayment(ctx context.Context, id string) (*Payment, error) {
	inv, err := s.d.Invoices.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("invoicePayment: %w", err)
	}
	if inv.External {
		return nil, fmt.Errorf("invoicePayment: %w", invoices.ErrExternalNotHere)
	}
	sender, err := s.sender(ctx)
	if err != nil {
		return nil, fmt.Errorf("invoicePayment: %w", err)
	}
	d := documents.FromInvoice(*inv, sender)
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return nil, fmt.Errorf("invoicePayment: %w", err)
	}
	withPaymentText(&d, *inv, w, s.today())
	return &Payment{Text: d.PaymentText, Reference: d.PaymentReference, Workflow: w}, nil
}

// PaymentText is an issued invoice's payment text as printed, filled in
// from its workflow: what the invoice keeps when it is issued.
func (s *Service) PaymentText(ctx context.Context, inv invoices.Invoice) (string, error) {
	sender, err := s.sender(ctx)
	if err != nil {
		return "", fmt.Errorf("paymentText: %w", err)
	}
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return "", fmt.Errorf("paymentText: %w", err)
	}
	d := documents.FromInvoice(inv, sender)
	withPaymentText(&d, inv, w, s.today())
	return d.PaymentText, nil
}

// SamplePaymentText is text filled in with a made-up invoice of the
// shop's, in lang: the workflow editor's preview.
func (s *Service) SamplePaymentText(ctx context.Context, text, lang string) (string, error) {
	company, err := s.d.Company.Execute(ctx)
	if err != nil {
		return "", fmt.Errorf("samplePaymentText: %w", err)
	}
	shop, err := s.d.Shop.Execute(ctx)
	if err != nil {
		return "", fmt.Errorf("samplePaymentText: %w", err)
	}
	d := sample(layouts.KindInvoice, documents.SenderFrom(*company), lang, shop.DefaultCurrency)
	return documents.FillPaymentText(d, text), nil
}

// workflow is the workflow a document following id goes by: that one,
// else the shop's default, else the standard workflow.
func (s *Service) workflow(ctx context.Context, id *string) (workflows.Workflow, error) {
	tenantID := tenant.IDFromContext(ctx)
	if s.d.Workflows == nil {
		return workflows.Standard(tenantID), nil
	}
	all, err := s.d.Workflows.Stored(ctx)
	if err != nil {
		return workflows.Workflow{}, err
	}
	return workflows.For(all, tenantID, id), nil
}

// withPaymentText fills in d's payment text from w, or keeps the text
// the invoice was issued with. A draft has no due date yet: it shows the
// one it would get if issued today (or on its chosen date).
func withPaymentText(d *documents.Document, inv invoices.Invoice, w workflows.Workflow, today time.Time) {
	if !d.Payable {
		return
	}
	if inv.Status == invoices.Issued && inv.PaymentText != "" {
		d.PaymentText = inv.PaymentText
		return
	}
	values := *d
	if values.DueDate == nil {
		issued := today
		if inv.IssueDate != nil {
			issued = *inv.IssueDate
		}
		due := issued.AddDate(0, 0, inv.PaymentTermDays)
		values.DueDate = &due
	}
	d.PaymentText = documents.FillPaymentText(values, w.PaymentText(d.Language))
}

func (s *Service) now() time.Time {
	if s.d.Now != nil {
		return s.d.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) today() time.Time { return s.now().Truncate(24 * time.Hour) }
