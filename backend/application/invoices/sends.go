package invoices

//events:none claiming a planned email for sending is send bookkeeping; how it ends raises invoices.invoice.sent, send_failed or send_cancelled (FinishSend)

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithSends keeps how invoices were sent.
func (s *Service) WithSends(r invoices.SendRepository) *Service {
	s.sends = r
	return s
}

// Sends is how an invoice was (or will be) sent, oldest first.
func (s *Service) Sends(ctx context.Context, invoiceID string) ([]invoices.Send, error) {
	var out []invoices.Send
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if _, err := s.repo.Get(ctx, invoiceID); err != nil {
			return err
		}
		var err error
		out, err = s.sends.List(ctx, invoiceID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("invoiceSends: %w", err)
	}
	return out, nil
}

// Send is one of an invoice's sends.
func (s *Service) Send(ctx context.Context, invoiceID, id string) (*invoices.Send, error) {
	var out *invoices.Send
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.sends.Get(ctx, invoiceID, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("invoiceSend: %w", err)
	}
	return out, nil
}

// RecordSend keeps a new send of an invoice of the shop in ctx, before
// any email goes, and announces it when it is already decided: sent
// (marked as sent by the shop) or planned for later (never to whom). An
// email going now is only claimed here; FinishSend tells how it ended.
//
// When the shop already sent with snd's idempotency key, nothing is
// kept and that first send is returned; the key used for another
// invoice is refused.
func (s *Service) RecordSend(ctx context.Context, snd *invoices.Send) (*invoices.Send, error) {
	var prev *invoices.Send
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		// Locked first and checked again under the lock: an invoice
		// reopened meanwhile is a draft, and is not sent.
		inv, err := s.repo.GetForUpdate(ctx, snd.InvoiceID)
		if err != nil {
			return err
		}
		if err := inv.CanSend(); err != nil {
			return err
		}
		snd.TenantID = tenant.IDFromContext(ctx)
		if prev, err = s.sends.Create(ctx, snd); err != nil || prev != nil {
			return err
		}
		switch {
		case snd.Waiting():
			return eventrecord.Record(ctx, s.outbox, events.InvoiceSendScheduled, inv.ID,
				eventrecord.Data{"number": inv.Number, "attach_ubl": snd.AttachUBL})
		case snd.SentAt != nil:
			return recordSent(ctx, s.outbox, inv.ID, inv.Number, *snd)
		case snd.FailedAt != nil:
			// The mail server's words may name whom it went to: kept with
			// the send, not in the event.
			return eventrecord.Record(ctx, s.outbox, events.InvoiceSendFailed, inv.ID, eventrecord.Data{
				"number": inv.Number, "planned": snd.ScheduledFor != nil})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("recordSend: %w", err)
	}
	if prev != nil && !snd.SameAs(*prev) {
		return nil, fmt.Errorf("recordSend: %w", invoices.ErrSendKeyReused)
	}
	return prev, nil
}

// ClaimSend takes a planned email of an invoice whose time has come at
// now for sending; nil when it is no longer waiting (another run took
// it, or it was sent or cancelled).
func (s *Service) ClaimSend(ctx context.Context, invoiceID, id string, now time.Time) (*invoices.Send, error) {
	var out *invoices.Send
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.sends.Claim(ctx, invoiceID, id, now)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("claimSend: %w", err)
	}
	return out, nil
}

// FinishSend stores how a send ended -- its email went out, failed, or
// (planned) was cancelled -- and announces how.
func (s *Service) FinishSend(ctx context.Context, snd *invoices.Send) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, snd.InvoiceID)
		if err != nil {
			return err
		}
		if err := s.sends.Update(ctx, snd); err != nil {
			return err
		}
		switch {
		case snd.CancelledAt != nil:
			return eventrecord.Record(ctx, s.outbox, events.InvoiceSendCancelled, inv.ID, eventrecord.Data{"number": inv.Number})
		case snd.SentAt != nil:
			return recordSent(ctx, s.outbox, inv.ID, inv.Number, *snd)
		case snd.FailedAt != nil:
			// The mail server's words may name whom it went to: kept with
			// the send, not in the event.
			return eventrecord.Record(ctx, s.outbox, events.InvoiceSendFailed, inv.ID, eventrecord.Data{
				"number": inv.Number, "planned": snd.ScheduledFor != nil})
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("finishSend: %w", err)
	}
	return nil
}

func recordSent(ctx context.Context, outbox eventrecord.Enqueuer, id, number string, snd invoices.Send) error {
	return eventrecord.Record(ctx, outbox, events.InvoiceSent, id, eventrecord.Data{
		"number": number, "method": string(snd.Method), "attach_ubl": snd.AttachUBL, "planned": snd.ScheduledFor != nil})
}

// DueSends is, across every shop, the planned emails whose time has come
// at now.
func (s *Service) DueSends(ctx context.Context, now time.Time) ([]invoices.SendDue, error) {
	var out []invoices.SendDue
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.db, func(ctx context.Context) error {
		var err error
		out, err = s.sends.Due(ctx, now)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("dueSends: %w", err)
	}
	return out, nil
}
