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
func (s *Service) recorded(ctx context.Context, inv *invoices.Invoice, in PaymentInput) (string, bool, error) {
	if in.Source == nil || s.payRefs == nil {
		return "", false, nil
	}
	stored := make([]paydedupe.Payment, len(inv.Payments))
	for i, p := range inv.Payments {
		stored[i] = PaymentOf(p)
	}
	id, found, linked, err := apppaydedupe.Recorded(ctx, s.payRefs, paydedupe.OnInvoice, stored, *in.Source,
		paydedupe.Candidate{PaidOn: in.PaidOn, AmountMinor: in.AmountMinor})
	if err != nil || !linked {
		return id, found, err
	}
	return id, true, eventrecord.Record(ctx, s.outbox, events.InvoicePaymentSourceLinked, id, eventrecord.Data{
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
	inv, _, err := s.recordPaymentID(ctx, invoiceID, in)
	return inv, err
}

// recordPaymentID is recordPayment that also says which payment records
// in: the one added, or the one of the invoice it was found to be.
func (s *Service) recordPaymentID(ctx context.Context, invoiceID string, in PaymentInput) (*invoices.Invoice, string, error) {
	// Locked first, so a reopen of it at the same time goes one way: the
	// payment is refused on the draft, or the reopen on the payment.
	inv, err := s.repo.GetForUpdate(ctx, invoiceID)
	if err != nil {
		return nil, "", err
	}
	if id, found, err := s.recorded(ctx, inv, in); err != nil || found {
		return inv, id, err
	}
	today, err := shopday.Today(ctx, s.shop, s.now())
	if err != nil {
		return nil, "", err
	}
	p, err := inv.NewPayment(in.PaidOn, in.AmountMinor, in.Note, today)
	if err != nil {
		return nil, "", err
	}
	p.CreatedAt, p.LedgerAccountID = today, in.LedgerAccountID
	out, err := s.addPayment(ctx, inv, &p, in.Source, today)
	return out, p.ID, err
}

// AddPaymentInTx records p, a payment made elsewhere (banking, from a
// bank transaction), in the caller's transaction: the same rules and
// event as RecordPayment.
func (s *Service) AddPaymentInTx(ctx context.Context, p *invoices.Payment) error {
	inv, err := s.repo.GetForUpdate(ctx, p.InvoiceID)
	if err != nil {
		return err
	}
	today, err := shopday.Today(ctx, s.shop, s.now())
	if err != nil {
		return err
	}
	_, err = s.addPayment(ctx, inv, p, nil, today)
	return err
}

// addPayment stores p on inv, keeps the id its source gave it, and
// records it as an event; it returns the invoice with it.
func (s *Service) addPayment(ctx context.Context, inv *invoices.Invoice, p *invoices.Payment, source *dedupe.Ref, today time.Time) (*invoices.Invoice, error) {
	if err := s.repo.AddPayment(ctx, p); err != nil {
		return nil, err
	}
	if source != nil && s.payRefs != nil {
		if err := apppaydedupe.Keep(ctx, s.payRefs, paydedupe.OnInvoice, p.ID, *source); err != nil {
			return nil, err
		}
	}
	out, err := s.repo.Get(ctx, inv.ID)
	if err != nil {
		return nil, err
	}
	data := eventrecord.Data{
		"invoice_id": inv.ID, "amount_minor_units": p.AmountMinor, "currency": inv.Currency,
		"paid_on": p.PaidOn.Format(time.DateOnly), "balance_minor_units": out.Settlement(today).Balance,
	}
	if p.BankTransactionID != nil {
		data["bank_transaction_id"] = *p.BankTransactionID
	}
	if err := eventrecord.Record(ctx, s.outbox, events.InvoicePaymentRecorded, p.ID, data); err != nil {
		return nil, err
	}
	if inv.Settlement(today).Balance <= 0 || out.Settlement(today).Balance > 0 {
		return out, nil
	}
	return out, s.sayPaidOnceSettled(ctx, out)
}

// sayPaidOnceSettled gives an issued invoice that a payment just settled
// in full its workflow's paid text, filled in as when it was issued, in
// the same transaction: the mirror of askToBePaid. Its PDF is printed from
// that text. An invoice that says so already, keeps no text of its own
// (issued before payment texts), is a credit note or was recorded from
// elsewhere is left as it is.
func (s *Service) sayPaidOnceSettled(ctx context.Context, inv *invoices.Invoice) error {
	if s.texts == nil || inv.Status != invoices.Issued || inv.PaymentText == "" || inv.External || inv.IsCreditNote() {
		return nil
	}
	says, err := s.texts.SaysPaid(ctx, *inv)
	if err != nil || says {
		return err
	}
	fresh := *inv
	fresh.PaymentText = ""
	text, err := s.texts.PaymentText(ctx, fresh, true)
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
	return eventrecord.Record(ctx, s.outbox, events.InvoicePaymentTextChanged, inv.ID, eventrecord.NewChanges().Set("says_paid", false, true))
}

// DeletePayment removes a payment recorded by mistake and returns the
// invoice without it. An invoice issued with the paid text that is left
// with money to pay asks to be paid again: its text is switched back in
// the same transaction, so its PDF no longer says it was paid.
func (s *Service) DeletePayment(ctx context.Context, invoiceID, paymentID string) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.deletePayment(ctx, invoiceID, paymentID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("deleteInvoicePayment: %w", err)
	}
	return out, nil
}

// DeletePaymentInTx is DeletePayment in the caller's transaction: how
// banking deletes the payment a bank match made when it is unlinked.
func (s *Service) DeletePaymentInTx(ctx context.Context, invoiceID, paymentID string) error {
	_, err := s.deletePayment(ctx, invoiceID, paymentID)
	return err
}

func (s *Service) deletePayment(ctx context.Context, invoiceID, paymentID string) (*invoices.Invoice, error) {
	inv, err := s.repo.Get(ctx, invoiceID)
	if err != nil {
		return nil, err
	}
	saidPaid := false
	if s.texts != nil {
		if saidPaid, err = s.texts.SaysPaid(ctx, *inv); err != nil {
			return nil, err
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
		return nil, invoices.ErrPaymentNotFound
	}
	if err := s.unlinkRefund(ctx, *inv, paymentID); err != nil {
		return nil, err
	}
	if err := s.repo.DeletePayment(ctx, invoiceID, paymentID); err != nil {
		return nil, err
	}
	out, err := s.repo.Get(ctx, invoiceID)
	if err != nil {
		return nil, err
	}
	data := eventrecord.Data{
		"invoice_id": inv.ID, "amount_minor_units": amount, "balance_minor_units": out.Settlement(s.now().UTC()).Balance,
	}
	if bankTx != nil {
		data["bank_transaction_id"] = *bankTx
	}
	if err := eventrecord.Record(ctx, s.outbox, events.InvoicePaymentDeleted, paymentID, data); err != nil {
		return nil, err
	}
	if !saidPaid || out.Settlement(s.now().UTC()).Balance <= 0 {
		return out, nil
	}
	return out, s.askToBePaid(ctx, out)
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
			return s.bookPayment(ctx, p)
		}
		return invoices.ErrPaymentNotFound
	})
	if err != nil {
		return fmt.Errorf("bookInvoicePaymentOn: %w", err)
	}
	return nil
}

// BookPaymentInTx books p, a payment that waited for its bank transaction,
// on the transaction p now names (p.BankTransactionID, p.BankLink), in the
// caller's transaction: how banking matches a waiting payment, with the
// same event as BookPaymentOn. The caller found p waiting.
func (s *Service) BookPaymentInTx(ctx context.Context, p invoices.Payment) error {
	return s.bookPayment(ctx, p)
}

// bookPayment stores where waiting payment p went (a bank transaction or
// a ledger account) and records it as an event.
func (s *Service) bookPayment(ctx context.Context, p invoices.Payment) error {
	if err := s.repo.BookPayment(ctx, p); err != nil {
		return err
	}
	data := eventrecord.Data{"invoice_id": p.InvoiceID}
	switch {
	case p.BankTransactionID != nil:
		data["bank_transaction_id"] = *p.BankTransactionID
	case p.LedgerAccountID != nil:
		data["ledger_account_id"] = *p.LedgerAccountID
	}
	return eventrecord.Record(ctx, s.outbox, events.InvoicePaymentBooked, p.ID, data)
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
