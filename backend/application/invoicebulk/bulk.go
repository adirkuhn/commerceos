// Package invoicebulk runs one action over a selection of invoices: send
// or mark them sent, record them paid, delete drafts, or gather their
// PDFs. Each invoice is handled on its own (its own transaction, its own
// events, as the single action does); one that cannot be handled is
// reported with why, and the rest go on.
package invoicebulk

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

type (
	invoiceService interface {
		Get(ctx context.Context, id string) (*invoices.Invoice, error)
		Issue(ctx context.Context, id string) (*invoices.Invoice, error)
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
}

// Send emails each invoice to the address it is billed to, with its
// workflow's email. External invoices are not sent from here, and an
// invoice without an address is left out.
func (s *Service) Send(ctx context.Context, ids []string, in SendInput) ([]invoices.BulkOutcome, error) {
	return s.each(ids, func(id string) error {
		if err := s.issueIfDraft(ctx, id, in.IssueDrafts); err != nil {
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
			Subject: email.Subject, Body: email.Body, AttachUBL: in.AttachUBL})
		return err
	})
}

// MarkSent records each invoice as sent by the shop itself.
func (s *Service) MarkSent(ctx context.Context, ids []string, issueDrafts bool) ([]invoices.BulkOutcome, error) {
	return s.each(ids, func(id string) error {
		if err := s.issueIfDraft(ctx, id, issueDrafts); err != nil {
			return err
		}
		_, err := s.docs.SendIssued(ctx, id, invoices.SendRequest{Method: invoices.SendManual})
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
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := map[string]int{}
	added := 0
	outcomes, err := s.each(ids, func(id string) error {
		f, err := s.docs.InvoicePDF(ctx, id)
		if err != nil {
			return err
		}
		w, err := zw.Create(uniqueName(names, f.Name))
		if err != nil {
			return err
		}
		if _, err := w.Write(f.Data); err != nil {
			return err
		}
		added++
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, nil, fmt.Errorf("invoicePDFs: %w", err)
	}
	if added == 0 {
		return nil, outcomes, nil
	}
	return &appdocuments.File{Name: fmt.Sprintf("invoices-%s.zip", s.now().Format("2006-01-02")), Data: buf.Bytes()}, outcomes, nil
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
	_, err = s.invoices.Issue(ctx, id)
	return err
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

// uniqueName is name, or name with a counter before its extension when
// already used.
func uniqueName(used map[string]int, name string) string {
	used[name]++
	n := used[name]
	if n == 1 {
		return name
	}
	ext := path.Ext(name)
	return fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext)
}
