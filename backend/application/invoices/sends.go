package invoices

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

// RecordSend keeps a new send of an invoice of the shop in ctx and
// announces it: sent, or planned for later (never to whom).
func (s *Service) RecordSend(ctx context.Context, snd *invoices.Send) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, snd.InvoiceID)
		if err != nil {
			return err
		}
		snd.TenantID = tenant.IDFromContext(ctx)
		if err := s.sends.Create(ctx, snd); err != nil {
			return err
		}
		if snd.Waiting() {
			return eventrecord.Record(ctx, s.outbox, events.InvoiceSendScheduled, inv.ID,
				eventrecord.Data{"number": inv.Number, "attach_ubl": snd.AttachUBL})
		}
		return recordSent(ctx, s.outbox, inv.ID, inv.Number, *snd)
	})
	if err != nil {
		return fmt.Errorf("recordSend: %w", err)
	}
	return nil
}

// FinishSend stores that a planned email went out or was cancelled, and
// announces which.
func (s *Service) FinishSend(ctx context.Context, snd *invoices.Send) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, snd.InvoiceID)
		if err != nil {
			return err
		}
		if err := s.sends.Update(ctx, snd); err != nil {
			return err
		}
		if snd.CancelledAt != nil {
			return eventrecord.Record(ctx, s.outbox, events.InvoiceSendCancelled, inv.ID, eventrecord.Data{"number": inv.Number})
		}
		return recordSent(ctx, s.outbox, inv.ID, inv.Number, *snd)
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
