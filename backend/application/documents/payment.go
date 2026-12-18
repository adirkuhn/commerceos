package documents

import (
	"context"
	"fmt"
	"strings"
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
	// Reference is what to mention when paying.
	Reference string
	// Provisional: a draft's number and reference, the ones its series
	// gives next; final when it is issued.
	Provisional bool
	// Workflow is the workflow it follows; its ID is "" for the
	// standard workflow of a shop that stored none.
	Workflow workflows.Workflow
	// Language is the document language the text is in.
	Language string
	// Template is the workflow's text in Language as typed, values in
	// braces: what changing it in place starts from.
	Template string
	// Editable: the invoice follows its workflow's text (a draft), so the
	// text can be changed in place; an issued one keeps its own.
	Editable bool
	// SaysPaid: an issued invoice keeps its workflow's paid text (see
	// SaysPaid).
	SaysPaid bool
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
	p, err := s.payment(ctx, *inv)
	if err != nil {
		return nil, fmt.Errorf("invoicePayment: %w", err)
	}
	return p, nil
}

// DraftPayment is the payment text under an invoice being made, not saved
// yet: the editor shows it from the first keystroke.
func (s *Service) DraftPayment(ctx context.Context, inv invoices.Invoice) (*Payment, error) {
	p, err := s.payment(ctx, inv)
	if err != nil {
		return nil, fmt.Errorf("draftPayment: %w", err)
	}
	return p, nil
}

func (s *Service) payment(ctx context.Context, inv invoices.Invoice) (*Payment, error) {
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return nil, err
	}
	d, err := s.invoiceAsPrinted(ctx, inv, w)
	if err != nil {
		return nil, err
	}
	values, err := s.withPaymentText(ctx, &d, inv, w)
	if err != nil {
		return nil, err
	}
	says, err := s.saysPaid(ctx, inv, w)
	if err != nil {
		return nil, err
	}
	return &Payment{Text: d.PaymentText, Reference: values.PaymentReference, Provisional: values.Number != d.Number, Workflow: w,
		Language: d.Language, Template: w.PaymentText(d.Language), Editable: d.Payable && inv.Status != invoices.Issued, SaysPaid: says}, nil
}

// SaysPaid reports whether an issued invoice keeps its workflow's paid
// text: it was issued with nothing left to pay (or paid in full later).
// Worked out from the text it keeps -- a paid text filled in for it, which
// differs from the text asking to be paid -- so nothing is stored apart.
// The paid texts it may keep are the workflow's own as it is now and the
// standard one: an invoice that took the standard text before the shop
// wrote its own still says paid. One whose own paid text the shop changed
// since is no longer recognised.
func (s *Service) SaysPaid(ctx context.Context, inv invoices.Invoice) (bool, error) {
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return false, fmt.Errorf("invoiceSaysPaid: %w", err)
	}
	says, err := s.saysPaid(ctx, inv, w)
	if err != nil {
		return false, fmt.Errorf("invoiceSaysPaid: %w", err)
	}
	return says, nil
}

func (s *Service) saysPaid(ctx context.Context, inv invoices.Invoice, w workflows.Workflow) (bool, error) {
	if inv.Status != invoices.Issued || inv.PaymentText == "" || inv.External || inv.IsCreditNote() {
		return false, nil
	}
	fresh := inv
	fresh.PaymentText = ""
	asks, err := s.invoiceAsPrinted(ctx, fresh, w)
	if err != nil {
		return false, err
	}
	if !asks.Payable {
		return false, nil
	}
	values, err := s.fillPaymentText(ctx, &asks, fresh, w, false)
	if err != nil {
		return false, err
	}
	for _, text := range []string{w.PaymentTextFor(asks.Language, true), workflows.StandardPaidPaymentText(asks.Language)} {
		paid := documents.FillPaymentText(values, text)
		if paid != asks.PaymentText && strings.TrimSpace(paid) == inv.PaymentText {
			return true, nil
		}
	}
	return false, nil
}

// PaymentText is an issued invoice's payment text as printed, filled in
// from its workflow: what the invoice keeps when it is issued. paid picks
// the workflow's text for an invoice with nothing left to pay.
func (s *Service) PaymentText(ctx context.Context, inv invoices.Invoice, paid bool) (string, error) {
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return "", fmt.Errorf("paymentText: %w", err)
	}
	d, err := s.invoiceAsPrinted(ctx, inv, w)
	if err != nil {
		return "", fmt.Errorf("paymentText: %w", err)
	}
	if _, err := s.fillPaymentText(ctx, &d, inv, w, paid); err != nil {
		return "", fmt.Errorf("paymentText: %w", err)
	}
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
// the invoice was issued with, and returns the values it was filled in
// with. A draft has no due date or number yet: it shows the due date it
// would get if issued today (or on its chosen date) and the number its
// workflow's series gives next, with that number's payment reference.
func (s *Service) withPaymentText(ctx context.Context, d *documents.Document, inv invoices.Invoice, w workflows.Workflow) (documents.Document, error) {
	return s.fillPaymentText(ctx, d, inv, w, false)
}

// fillPaymentText is withPaymentText from w's paid text when paid.
func (s *Service) fillPaymentText(ctx context.Context, d *documents.Document, inv invoices.Invoice, w workflows.Workflow, paid bool) (documents.Document, error) {
	values := *d
	if !d.Payable {
		return values, nil
	}
	if inv.Status == invoices.Issued && inv.PaymentText != "" {
		d.PaymentText = inv.PaymentText
		return values, nil
	}
	shop, err := s.shopDay(ctx)
	if err != nil {
		return values, err
	}
	issued := shop.Today(s.now())
	if inv.IssueDate != nil {
		issued = *inv.IssueDate
	}
	if values.DueDate == nil {
		due := issued.AddDate(0, 0, inv.PaymentTermDays)
		values.DueDate = &due
	}
	if values.Number == "" {
		n, err := s.expectedNumber(ctx, w, issued.Year())
		if err != nil {
			return values, err
		}
		values.Number = n
		values.PaymentReference = invoices.Invoice{Number: n}.PaymentReference()
	}
	d.PaymentText = documents.FillPaymentText(values, w.PaymentTextFor(d.Language, paid))
	return values, nil
}

// expectedNumber is the number an invoice following w and issued in year
// would get now: the next of its series.
func (s *Service) expectedNumber(ctx context.Context, w workflows.Workflow, year int) (string, error) {
	f := w.NumberFormat
	if f == "" {
		f = workflows.StandardNumberFormat
	}
	n := 1
	if s.d.Numbers != nil {
		err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
			var err error
			n, err = s.d.Numbers.PeekNumber(ctx, string(f), f.SeriesYear(year))
			return err
		})
		if err != nil {
			return "", err
		}
	}
	return f.Number(year, n), nil
}

func (s *Service) now() time.Time {
	if s.d.Now != nil {
		return s.d.Now().UTC()
	}
	return time.Now().UTC()
}
