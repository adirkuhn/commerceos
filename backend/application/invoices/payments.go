package invoices

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	apppaydedupe "github.com/adirkuhn/commerceos/application/paydedupe"
	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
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
	// Source is the source recording it (an import, an order rule) and
	// the id it gave the payment; nil for one typed in. A payment from a
	// source is recorded once: when the invoice has it already (from any
	// source, see application/paydedupe Recorded) it is linked to that
	// one instead.
	Source *dedupe.Ref
}

// WithPaymentRefs keeps the ids sources gave payments, so a source's
// payment the invoice has already is linked, not recorded twice.
func (s *Service) WithPaymentRefs(r paydedupe.Refs) *Service {
	s.payRefs = r
	return s
}

// recorded is the invoice's payment the source's one is, if stored
// already (see apppaydedupe.Recorded); a new link is recorded as an
// event.
func (s *Service) recorded(ctx context.Context, inv *invoices.Invoice, in PaymentInput) (bool, error) {
	if in.Source == nil || s.payRefs == nil {
		return false, nil
	}
	stored := make([]paydedupe.Payment, len(inv.Payments))
	for i, p := range inv.Payments {
		stored[i] = PaymentOf(p)
	}
	id, found, linked, err := apppaydedupe.Recorded(ctx, s.payRefs, paydedupe.OnInvoice, stored, *in.Source,
		paydedupe.Candidate{PaidOn: in.PaidOn, AmountMinor: in.AmountMinor})
	if err != nil || !linked {
		return found, err
	}
	return true, eventrecord.Record(ctx, s.outbox, events.InvoicePaymentSourceLinked, id, eventrecord.Data{
		"invoice_id": inv.ID, "source": in.Source.Source,
	})
}

// PaymentOf is an invoice's payment as payment dedupe compares it.
func PaymentOf(p invoices.Payment) paydedupe.Payment {
	return paydedupe.Payment{ID: p.ID, DocumentID: p.InvoiceID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor,
		BankTransactionID: p.BankTransactionID, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt}
}

// RecordPayment records money received for (or paid back on) an issued
// invoice and returns the invoice with it.
func (s *Service) RecordPayment(ctx context.Context, invoiceID string, in PaymentInput) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.recordPayment(ctx, invoiceID, in)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("recordInvoicePayment: %w", err)
	}
	return out, nil
}

// recordPayment is RecordPayment in the caller's transaction.
func (s *Service) recordPayment(ctx context.Context, invoiceID string, in PaymentInput) (*invoices.Invoice, error) {
	inv, err := s.repo.Get(ctx, invoiceID)
	if err != nil {
		return nil, err
	}
	if found, err := s.recorded(ctx, inv, in); err != nil || found {
		return inv, err
	}
	today, err := shopday.Today(ctx, s.shop, s.now())
	if err != nil {
		return nil, err
	}
	p, err := inv.NewPayment(in.PaidOn, in.AmountMinor, in.Note, today)
	if err != nil {
		return nil, err
	}
	p.CreatedAt, p.LedgerAccountID = today, in.LedgerAccountID
	if err := s.repo.AddPayment(ctx, &p); err != nil {
		return nil, err
	}
	if in.Source != nil && s.payRefs != nil {
		if err := apppaydedupe.Keep(ctx, s.payRefs, paydedupe.OnInvoice, p.ID, *in.Source); err != nil {
			return nil, err
		}
	}
	out, err := s.repo.Get(ctx, invoiceID)
	if err != nil {
		return nil, err
	}
	return out, eventrecord.Record(ctx, s.outbox, events.InvoicePaymentRecorded, p.ID, eventrecord.Data{
		"invoice_id": inv.ID, "amount_minor_units": p.AmountMinor, "currency": inv.Currency,
		"paid_on": p.PaidOn.Format(time.DateOnly), "balance_minor_units": out.Settlement(today).Balance,
	})
}

// DeletePayment removes a payment recorded by mistake and returns the
// invoice without it. An invoice issued with the paid text that is left
// with money to pay asks to be paid again: its text is switched back in
// the same transaction, so its PDF no longer says it was paid.
func (s *Service) DeletePayment(ctx context.Context, invoiceID, paymentID string) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		saidPaid := false
		if s.texts != nil {
			if saidPaid, err = s.texts.SaysPaid(ctx, *inv); err != nil {
				return err
			}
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
		if err := eventrecord.Record(ctx, s.outbox, events.InvoicePaymentDeleted, paymentID, data); err != nil {
			return err
		}
		if !saidPaid || out.Settlement(s.now().UTC()).Balance <= 0 {
			return nil
		}
		return s.askToBePaid(ctx, out)
	})
	if err != nil {
		return nil, fmt.Errorf("deleteInvoicePayment: %w", err)
	}
	return out, nil
}

// askToBePaid gives an issued invoice that said it was paid the text
// asking to be paid, filled in as when it was issued.
func (s *Service) askToBePaid(ctx context.Context, inv *invoices.Invoice) error {
	fresh := *inv
	fresh.PaymentText = ""
	text, err := s.texts.PaymentText(ctx, fresh, false)
	if err != nil {
		return err
	}
	if err := inv.FixPaymentText(text); err != nil {
		return err
	}
	inv.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, inv); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.InvoicePaymentTextChanged, inv.ID, eventrecord.NewChanges().Set("says_paid", true, false))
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
