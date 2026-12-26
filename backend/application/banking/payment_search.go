package banking

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// WithPaymentSearch lets a sales invoice or incoming document find its
// payment among all the shop's transactions (SearchPayments).
func (s *Service) WithPaymentSearch(f banking.PaymentFinder) *Service {
	s.paymentFinder = f
	return s
}

// WithPeriodLocks tells which days are locked, so a match can say on
// which day its payment is booked (bookedOn).
func (s *Service) WithPeriodLocks(l PeriodLocks) *Service {
	s.locks = l
	return s
}

// bookedOn tells, for a transaction's day, the day a match's payment is
// booked on when that day is in a closed year or a filed VAT period: the
// first open day, where posting moves a late change (posting.Decide). The
// payment keeps the transaction's day; entries in the locked period stay
// as they are. Nil for an open day, and for a day before the books start
// (not booked at all). A match does not change any VAT: its payment
// entry has no VAT line, so matching is allowed in a locked period.
func (s *Service) bookedOn(ctx context.Context) (func(time.Time) *time.Time, error) {
	none := func(time.Time) *time.Time { return nil }
	if s.locks == nil {
		return none, nil
	}
	l, err := s.locks.Lock(ctx)
	if err != nil {
		return nil, err
	}
	filed := periods.Lock{YearsTo: l.YearsTo, VATTo: l.VATTo}
	if filed.Date() == nil {
		return none, nil
	}
	return func(day time.Time) *time.Time {
		if !filed.Locked(day) {
			return nil
		}
		on := l.Open(day)
		return &on
	}, nil
}

// PaymentSearchInput asks for the transactions that could pay a sales
// invoice (InvoiceID) or an incoming document (IncomingID).
type PaymentSearchInput struct {
	InvoiceID  string
	IncomingID string
	// AmountMin and AmountMax bound the amount, positive; both the same
	// for an exact amount.
	AmountMin, AmountMax *int64
	From, To             *time.Time
	Text                 string
	Page                 int
	PerPage              int
}

// WaitingPayment is a document's payment typed in by hand that waits for
// its bank transaction. AmountMinor is positive, as a link takes it.
type WaitingPayment struct {
	ID          string
	PaidOn      time.Time
	AmountMinor int64
}

// PaymentTarget is the document a payment is searched for.
type PaymentTarget struct {
	Kind banking.Target
	ID   string
	// Label is the invoice's number, the document's reference.
	Label    string
	Currency string
	// OpenMinor is what is still open of it, positive.
	OpenMinor int64
	// MoneyIn: money coming in pays it (a sales invoice, a supplier's
	// refund); else money going out (a bill, a refund to a customer).
	MoneyIn bool
	// Waiting are its payments typed in that wait for their bank
	// transaction, going the money's way.
	Waiting []WaitingPayment
}

// PaymentSearch is what could pay a document: the likeliest
// transactions, then those the search finds, a page of them.
type PaymentSearch struct {
	Target      PaymentTarget
	Suggestions []banking.TransactionSuggestion
	Results     []banking.FoundTransaction
	Total       int
}

// Bounds of a payment search.
const (
	paymentLeads       = 200
	paymentSuggestions = 8
	paymentPerPage     = 20
	paymentPerPageMax  = 100
)

// SearchPayments searches all of the shop's transactions for a
// document's payment: the open ones that likely pay it, ranked as the
// bank side ranks documents, then any the filters find, matched or not
// (what is left of each tells whether it can still be linked). Linking
// one is Link, as from the bank side.
func (s *Service) SearchPayments(ctx context.Context, in PaymentSearchInput) (*PaymentSearch, error) {
	var out *PaymentSearch
	err := s.run(ctx, "searchBankPayments", func(ctx context.Context) error {
		if s.paymentFinder == nil || s.match == nil {
			return banking.ErrSearchTarget
		}
		c, target, err := s.paymentTarget(ctx, in)
		if err != nil {
			return err
		}
		out = &PaymentSearch{Target: target}
		signed := c.OpenMinor
		if !target.MoneyIn {
			signed = -signed
		}
		leads, err := s.paymentFinder.PaymentLeads(ctx, banking.LeadFilter{Currency: target.Currency, MoneyIn: target.MoneyIn,
			AmountMinor: signed, IBAN: bank.NormalizeIBAN(c.PartyIBAN), Mentions: c.Mentions(), Limit: paymentLeads})
		if err != nil {
			return err
		}
		out.Suggestions = banking.SuggestTransactions(c, leads, paymentSuggestions)
		per := in.PerPage
		if per <= 0 || per > paymentPerPageMax {
			per = paymentPerPage
		}
		out.Results, out.Total, err = s.paymentFinder.FindTransactions(ctx, banking.PaymentFilter{Currency: target.Currency,
			MoneyIn: target.MoneyIn, AmountMin: in.AmountMin, AmountMax: in.AmountMax, From: in.From, To: in.To,
			Text: strings.TrimSpace(in.Text), Page: max(in.Page, 1), PerPage: per})
		if err != nil {
			return err
		}
		if out.Results == nil {
			out.Results = []banking.FoundTransaction{}
		}
		booked, err := s.bookedOn(ctx)
		if err != nil {
			return err
		}
		for i := range out.Results {
			out.Results[i].BookedOn = booked(out.Results[i].BookingDate)
		}
		for i := range out.Suggestions {
			out.Suggestions[i].BookedOn = booked(out.Suggestions[i].BookingDate)
		}
		return nil
	})
	return out, err
}

// paymentTarget reads the document searched for: as a candidate for the
// scoring, and as the search tells it. A document that takes no payment
// -- a draft, a credit note of a sales invoice (its credit sits on the
// invoice), one settled with nothing waiting -- is ErrTargetNotOpen.
func (s *Service) paymentTarget(ctx context.Context, in PaymentSearchInput) (banking.Candidate, PaymentTarget, error) {
	today := s.now().UTC()
	switch {
	case in.InvoiceID != "" && in.IncomingID == "":
		inv, err := s.invoices.Get(ctx, in.InvoiceID)
		if err != nil {
			return banking.Candidate{}, PaymentTarget{}, err
		}
		if inv.Status != invoices.Issued || inv.IsCreditNote() {
			return banking.Candidate{}, PaymentTarget{}, banking.ErrTargetNotOpen
		}
		var ibans map[string]string
		if inv.CustomerID != nil {
			if ibans, err = s.match.CustomerIBANs(ctx, []string{*inv.CustomerID}); err != nil {
				return banking.Candidate{}, PaymentTarget{}, err
			}
		}
		open := inv.Settlement(today).Balance
		var waiting []WaitingPayment
		for _, p := range inv.Payments {
			if p.Waiting() {
				waiting = append(waiting, WaitingPayment{ID: p.ID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor})
			}
		}
		c := invoiceCandidate(*inv, open, ibans)
		c.Date = inv.IssueDate
		return target(c, banking.TargetInvoice, inv.ID, inv.Number, inv.Currency, open, waiting)
	case in.IncomingID != "" && in.InvoiceID == "":
		d, err := s.incoming.Get(ctx, in.IncomingID)
		if err != nil {
			return banking.Candidate{}, PaymentTarget{}, err
		}
		if d.Status != incoming.Booked || !d.Kind.Payable() {
			return banking.Candidate{}, PaymentTarget{}, banking.ErrTargetNotOpen
		}
		var ibans map[string]string
		if d.SupplierID != nil {
			if ibans, err = s.match.SupplierIBANs(ctx, []string{*d.SupplierID}); err != nil {
				return banking.Candidate{}, PaymentTarget{}, err
			}
		}
		inBatch, err := s.batchItemsByDocument(ctx)
		if err != nil {
			return banking.Candidate{}, PaymentTarget{}, err
		}
		open := d.Settlement(today).Balance
		var waiting []WaitingPayment
		for _, p := range d.Payments {
			if p.Waiting() {
				waiting = append(waiting, WaitingPayment{ID: p.ID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor})
			}
		}
		c := incomingCandidate(*d, open, ibans, inBatch)
		c.Date = d.DocumentDate
		return target(c, banking.TargetIncoming, d.ID, d.Reference, d.Currency, open, waiting)
	}
	return banking.Candidate{}, PaymentTarget{}, banking.ErrSearchTarget
}

// target finishes a payment target: the money's way follows the open
// balance (positive is owed to the shop on an invoice, by it on an
// incoming document), or with nothing open the waiting payments'. The
// candidate's open amount is the balance, or with nothing open the first
// waiting payment's: the money to find.
func target(c banking.Candidate, kind banking.Target, id, label, currency string, open int64,
	waiting []WaitingPayment) (banking.Candidate, PaymentTarget, error) {
	way := open
	if way == 0 && len(waiting) > 0 {
		way = waiting[0].AmountMinor
	}
	if way == 0 {
		return banking.Candidate{}, PaymentTarget{}, banking.ErrTargetNotOpen
	}
	t := PaymentTarget{Kind: kind, ID: id, Label: label, Currency: currency, OpenMinor: abs(open), MoneyIn: (kind == banking.TargetInvoice) == (way > 0)}
	for _, w := range waiting {
		if (w.AmountMinor > 0) == (way > 0) {
			w.AmountMinor = abs(w.AmountMinor)
			t.Waiting = append(t.Waiting, w)
		}
	}
	if open == 0 {
		c.OpenMinor, c.Refund = t.Waiting[0].AmountMinor, way < 0
	}
	return c, t, nil
}

// linkWaitingInvoicePayment links a sales invoice's payment that waits for
// its bank transaction to t, for the payment's own amount: booked through
// the invoices use case, as a waiting payment the bank side finds.
func (s *Service) linkWaitingInvoicePayment(ctx context.Context, t banking.Transaction, invoiceID, paymentID string) error {
	inv, err := s.invoices.Get(ctx, invoiceID)
	if err != nil {
		return err
	}
	var p *invoices.Payment
	for i := range inv.Payments {
		if inv.Payments[i].ID == paymentID {
			p = &inv.Payments[i]
		}
	}
	switch {
	case p == nil:
		return invoices.ErrPaymentNotFound
	case !p.Waiting():
		return invoices.ErrPaymentBooked
	}
	if err := s.waitingFits(ctx, t, inv.Currency, p.AmountMinor); err != nil {
		return err
	}
	p.BankTransactionID, p.BankLink = &t.ID, string(banking.ViaManual)
	if err := s.invoicePays.BookPaymentInTx(ctx, *p); err != nil {
		return err
	}
	return s.matchedWaiting(ctx, t, banking.TargetInvoice, inv.ID, banking.ViaManual, p.AmountMinor)
}

// linkWaitingIncomingPayment is linkWaitingInvoicePayment for an incoming
// document, whose payments count the other way.
func (s *Service) linkWaitingIncomingPayment(ctx context.Context, t banking.Transaction, documentID, paymentID string) error {
	d, err := s.incoming.Get(ctx, documentID)
	if err != nil {
		return err
	}
	var p *incoming.Payment
	for i := range d.Payments {
		if d.Payments[i].ID == paymentID {
			p = &d.Payments[i]
		}
	}
	switch {
	case p == nil:
		return incoming.ErrPaymentNotFound
	case !p.Waiting():
		return incoming.ErrPaymentBooked
	}
	if err := s.waitingFits(ctx, t, d.Currency, -p.AmountMinor); err != nil {
		return err
	}
	p.BankTransactionID, p.BankLink = &t.ID, string(banking.ViaManual)
	if err := s.incomingPays.BookPaymentInTx(ctx, *p); err != nil {
		return err
	}
	return s.matchedWaiting(ctx, t, banking.TargetIncoming, d.ID, banking.ViaManual, -p.AmountMinor)
}

// waitingFits checks that linked (with t's sign) fits what is open of t,
// in t's account's currency.
func (s *Service) waitingFits(ctx context.Context, t banking.Transaction, currency string, linked int64) error {
	if err := banking.CheckLink(t.AmountMinor, t.LinkedMinor, linked); err != nil {
		return err
	}
	a, err := s.repo.GetAccount(ctx, t.AccountID)
	if err != nil {
		return err
	}
	if currency != a.Currency {
		return banking.ErrCurrencyDiffers
	}
	return nil
}
