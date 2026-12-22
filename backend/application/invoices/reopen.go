package invoices

import (
	"context"
	"errors"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ReopenFactsReader reads, in the caller's transaction, how many sends
// and credit notes an invoice has (infrastructure/repositories.InvoiceRepo).
type ReopenFactsReader interface {
	ReopenFacts(ctx context.Context, invoiceID string) (invoices.ReopenFacts, error)
}

// Reopen is what taking an issued invoice back to a draft needs.
type Reopen struct {
	Facts ReopenFactsReader
	Locks Locks
}

// WithReopen lets the shop take an issued invoice nobody has seen yet back
// to a draft that keeps its number (#281).
func (s *Service) WithReopen(r Reopen) *Service {
	s.reopen = &r
	return s
}

// ErrReopenOff means the service was built without what reopening needs.
var ErrReopenOff = errors.New("invoices: reopening issued invoices is not set up in this service")

// CheckReopen says whether the invoice may be reopened now: nil, or the
// refusal Reopen would give (invoices.CheckReopen).
func (s *Service) CheckReopen(ctx context.Context, id string) error {
	if s.reopen == nil {
		return ErrReopenOff
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		return s.checkReopen(ctx, *inv)
	})
	if err != nil {
		return fmt.Errorf("checkReopenInvoice: %w", err)
	}
	return nil
}

func (s *Service) checkReopen(ctx context.Context, inv invoices.Invoice) error {
	facts, err := s.reopen.Facts.ReopenFacts(ctx, inv.ID)
	if err != nil {
		return err
	}
	lock, err := s.reopen.Locks.Lock(ctx)
	if err != nil {
		return err
	}
	return invoices.CheckReopen(inv, facts, lock)
}

// Reopen takes an issued invoice that was never sent, is unpaid and not
// credited, and is dated in an open period back to a draft. It keeps its
// number (the counter is not touched) and issue date; issuing it again
// reuses that number, works its due date out again and picks its payment
// text again. Its journal entry is reversed (the event posts it again,
// as a draft: none) and posted anew when it is issued again.
func (s *Service) Reopen(ctx context.Context, id string) (*invoices.Invoice, error) {
	if s.reopen == nil {
		return nil, ErrReopenOff
	}
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		// Locked first: a payment or send of it waits, and is then refused.
		inv, err := s.repo.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := s.checkReopen(ctx, *inv); err != nil {
			return err
		}
		before := *inv
		inv.Reopen(s.now().UTC())
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceReopened, inv.ID, eventrecord.Data{"number": inv.Number},
			eventrecord.NewChanges().
				Set("status", string(before.Status), string(inv.Status)).
				Set("due_date", before.DueDate, inv.DueDate).
				Set("payment_text", before.PaymentText, inv.PaymentText))
	})
	if err != nil {
		return nil, fmt.Errorf("reopenInvoice: %w", err)
	}
	return &out, nil
}
