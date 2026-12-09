package invoices

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// PaymentInput is a payment as typed; a negative amount pays back.
type PaymentInput struct {
	PaidOn      time.Time
	AmountMinor int64
	Note        string
	// LedgerAccountID is the account a payment that did not pass the bank
	// was booked on (paid from a loan, a difference written off); nil
	// waits on the suspense account for its bank transaction.
	LedgerAccountID *string
}

// RecordPayment records money received for (or paid back on) an issued
// invoice and returns the invoice with it.
func (s *Service) RecordPayment(ctx context.Context, invoiceID string, in PaymentInput) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		today, err := shopday.Today(ctx, s.shop, s.now())
		if err != nil {
			return err
		}
		p, err := inv.NewPayment(in.PaidOn, in.AmountMinor, in.Note, today)
		if err != nil {
			return err
		}
		p.CreatedAt, p.LedgerAccountID = today, in.LedgerAccountID
		if err := s.repo.AddPayment(ctx, &p); err != nil {
			return err
		}
		if out, err = s.repo.Get(ctx, invoiceID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoicePaymentRecorded, p.ID, eventrecord.Data{
			"invoice_id": inv.ID, "amount_minor_units": p.AmountMinor, "currency": inv.Currency,
			"paid_on": p.PaidOn.Format(time.DateOnly), "balance_minor_units": out.Settlement(today).Balance,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("recordInvoicePayment: %w", err)
	}
	return out, nil
}

// DeletePayment removes a payment recorded by mistake and returns the
// invoice without it.
func (s *Service) DeletePayment(ctx context.Context, invoiceID, paymentID string) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		var amount int64
		var bankTx *string
		found := false
		for _, p := range inv.Payments {
			if p.ID == paymentID {
				amount, bankTx, found = p.AmountMinor, p.BankTransactionID, true
			}
		}
		if !found {
			return invoices.ErrPaymentNotFound
		}
		if err := s.repo.DeletePayment(ctx, invoiceID, paymentID); err != nil {
			return err
		}
		if out, err = s.repo.Get(ctx, invoiceID); err != nil {
			return err
		}
		data := eventrecord.Data{
			"invoice_id": inv.ID, "amount_minor_units": amount, "balance_minor_units": out.Settlement(s.now().UTC()).Balance,
		}
		if bankTx != nil {
			data["bank_transaction_id"] = *bankTx
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoicePaymentDeleted, paymentID, data)
	})
	if err != nil {
		return nil, fmt.Errorf("deleteInvoicePayment: %w", err)
	}
	return out, nil
}

// BookPaymentOn books a payment that waits for its bank transaction on the
// account it was paid from instead: no bank transaction will come.
func (s *Service) BookPaymentOn(ctx context.Context, invoiceID, paymentID, accountID string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		for _, p := range inv.Payments {
			if p.ID != paymentID {
				continue
			}
			if !p.Waiting() {
				return invoices.ErrPaymentBooked
			}
			p.LedgerAccountID = &accountID
			if err := s.repo.BookPayment(ctx, p); err != nil {
				return err
			}
			return eventrecord.Record(ctx, s.outbox, events.InvoicePaymentBooked, p.ID, eventrecord.Data{
				"invoice_id": inv.ID, "ledger_account_id": accountID,
			})
		}
		return invoices.ErrPaymentNotFound
	})
	if err != nil {
		return fmt.Errorf("bookInvoicePaymentOn: %w", err)
	}
	return nil
}

// CreateCreditNote drafts a credit note for an issued invoice: its lines
// negated, to be edited down when only part is credited.
func (s *Service) CreateCreditNote(ctx context.Context, invoiceID string) (*invoices.Invoice, error) {
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		note, err := inv.CreditNote()
		if err != nil {
			return err
		}
		note.TenantID = tenant.IDFromContext(ctx)
		note.CreatedAt, note.UpdatedAt = s.now().UTC(), s.now().UTC()
		if err := s.repo.Create(ctx, &note); err != nil {
			return err
		}
		out = note
		return s.recordCreated(ctx, note)
	})
	if err != nil {
		return nil, fmt.Errorf("creditInvoice: %w", err)
	}
	return &out, nil
}
