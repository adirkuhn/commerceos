// Package invoicebulk runs one action over a selection of invoices: send
// or mark them sent, record them paid, delete drafts, or gather their
// PDFs. Each invoice is handled on its own (its own transaction, its own
// events, as the single action does); one that cannot be handled is
// reported with why, and the rest go on.
package invoicebulk

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/bulkzip"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/sendstate"
)

type (
	invoiceService interface {
		Get(ctx context.Context, id string) (*invoices.Invoice, error)
		// IssueByHand issues as the shop does by hand: one made from a
		// paid order records the order's payment too.
		IssueByHand(ctx context.Context, id string) (*invoices.Invoice, error)
		// OrderPayment is the payment of an issued invoice's order, or
		// why it is not recorded.
		OrderPayment(ctx context.Context, invoiceID string) (*appinvoices.OrderPayment, error)
		DeleteDraft(ctx context.Context, id string) error
		RecordPayment(ctx context.Context, invoiceID string, in appinvoices.PaymentInput) (*invoices.Invoice, error)
	}
	documentService interface {
		InvoiceEmail(ctx context.Context, id string) (*appdocuments.InvoiceEmail, error)
		SendIssued(ctx context.Context, id string, in invoices.SendRequest) (*invoices.Send, error)
		InvoicePDF(ctx context.Context, id string) (*appdocuments.File, error)
	}
)

// Service runs bulk actions over invoices.
type Service struct {
	invoices invoiceService
	docs     documentService
	now      func() time.Time
}

func New(inv invoiceService, docs documentService) *Service {
	return &Service{invoices: inv, docs: docs, now: time.Now}
}

// WithClock sets what today is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// SendInput is how a selection is sent. IssueDrafts issues the drafts
// among them first (the caller asked); without it a draft is reported
// not issued.
type SendInput struct {
	AttachUBL   bool
	IssueDrafts bool
	// Key is the run's idempotency key: a repeat of the same run sends
	// each invoice once. Optional.
	Key string
}

// Send emails each invoice to the address it is billed to, with its
// workflow's email. External invoices are not sent from here, and an
// invoice without an address is left out. So is one whose order was paid
// at checkout while its payment is not recorded on it (a draft is issued
// all the same, as by hand): it asks to be paid, and the customer paid.
func (s *Service) Send(ctx context.Context, ids []string, in SendInput) ([]invoices.BulkOutcome, error) {
	return s.each(ids, func(id string) error {
		if err := s.issueIfDraft(ctx, id, in.IssueDrafts); err != nil {
			return err
		}
		if err := s.paidAtCheckout(ctx, id); err != nil {
			return err
		}
		email, err := s.docs.InvoiceEmail(ctx, id)
		if err != nil {
			return err
		}
		if len(email.To) == 0 {
			return invoices.ErrBulkNoEmail
		}
		_, err = s.docs.SendIssued(ctx, id, invoices.SendRequest{Method: invoices.SendEmail, Recipients: email.To,
			Subject: email.Subject, Body: email.Body, AttachUBL: in.AttachUBL, IdempotencyKey: sendstate.KeyFor(in.Key, id)})
		return err
	})
}

// MarkSent records each invoice as sent by the shop itself; key is the
// run's idempotency key (optional).
func (s *Service) MarkSent(ctx context.Context, ids []string, issueDrafts bool, key string) ([]invoices.BulkOutcome, error) {
	return s.each(ids, func(id string) error {
		if err := s.issueIfDraft(ctx, id, issueDrafts); err != nil {
			return err
		}
		_, err := s.docs.SendIssued(ctx, id, invoices.SendRequest{Method: invoices.SendManual, IdempotencyKey: sendstate.KeyFor(key, id)})
		return err
	})
}

// Pay records each issued invoice as paid in full today.
func (s *Service) Pay(ctx context.Context, ids []string) ([]invoices.BulkOutcome, error) {
	return s.each(ids, func(id string) error {
		inv, err := s.invoices.Get(ctx, id)
		if err != nil {
			return err
		}
		today := s.now()
		amount, err := inv.PayInFull(today)
		if err != nil {
			return err
		}
		_, err = s.invoices.RecordPayment(ctx, id, appinvoices.PaymentInput{PaidOn: today, AmountMinor: amount})
		return err
	})
}

// Delete deletes the drafts; issued invoices are kept.
func (s *Service) Delete(ctx context.Context, ids []string) ([]invoices.BulkOutcome, error) {
	return s.each(ids, func(id string) error { return s.invoices.DeleteDraft(ctx, id) })
}

// PDFs is the invoices' PDFs in one zip file, each named as it would be
// on its own (a repeated name gets a counter). Invoices that could not be
// printed are reported and left out; when none could, there is no file.
func (s *Service) PDFs(ctx context.Context, ids []string) (*appdocuments.File, []invoices.BulkOutcome, error) {
	if _, err := invoices.BulkIDs(ids); err != nil {
		return nil, nil, err
	}
	data, outcomes, err := bulkzip.Zip(ids, func(id string) (*bulkzip.File, error) {
		f, err := s.docs.InvoicePDF(ctx, id)
		if err != nil {
			return nil, err
		}
		return &bulkzip.File{Name: f.Name, Data: f.Data}, nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("invoicePDFs: %w", err)
	}
	out := make([]invoices.BulkOutcome, len(outcomes))
	for i, o := range outcomes {
		out[i] = invoices.BulkOutcome{InvoiceID: o.ID, Err: o.Err}
	}
	if data == nil {
		return nil, out, nil
	}
	return &appdocuments.File{Name: fmt.Sprintf("invoices-%s.zip", s.now().Format("2006-01-02")), Data: data}, out, nil
}

func (s *Service) issueIfDraft(ctx context.Context, id string, issue bool) error {
	inv, err := s.invoices.Get(ctx, id)
	if err != nil {
		return err
	}
	if inv.Status != invoices.Draft {
		return nil
	}
	if !issue {
		return invoices.ErrNotIssued
	}
	_, err = s.invoices.IssueByHand(ctx, id)
	return err
}

// paidAtCheckout is an OrderPaymentHeldError when the issued invoice's
// order was paid at checkout and its payment is not recorded on it.
func (s *Service) paidAtCheckout(ctx context.Context, id string) error {
	p, err := s.invoices.OrderPayment(ctx, id)
	if err != nil {
		return err
	}
	if p.State.PaidUnrecorded() {
		return &invoices.OrderPaymentHeldError{Reason: string(p.State)}
	}
	return nil
}

// each runs do for every invoice of the selection, keeping its outcome.
func (s *Service) each(ids []string, do func(id string) error) ([]invoices.BulkOutcome, error) {
	ids, err := invoices.BulkIDs(ids)
	if err != nil {
		return nil, err
	}
	out := make([]invoices.BulkOutcome, len(ids))
	for i, id := range ids {
		out[i] = invoices.BulkOutcome{InvoiceID: id, Err: do(id)}
	}
	return out, nil
}
