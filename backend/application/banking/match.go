package banking

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Invoices is what matching reads of the sales invoices.
type Invoices interface {
	Get(ctx context.Context, id string) (*invoices.Invoice, error)
	List(ctx context.Context, f invoices.Filter) ([]invoices.Invoice, error)
}

// InvoicePayments records, books and deletes a sales invoice's payment
// through the invoices use case, in matching's transaction: the invoice's
// rules apply (an invoice that said it was paid asks to be paid again when
// its payment goes) and it records the payment's events.
type InvoicePayments interface {
	AddPaymentInTx(ctx context.Context, p *invoices.Payment) error
	BookPaymentInTx(ctx context.Context, p invoices.Payment) error
	DeletePaymentInTx(ctx context.Context, invoiceID, paymentID string) error
}

// Incoming is what matching reads of the incoming documents.
type Incoming interface {
	Get(ctx context.Context, id string) (*incoming.Document, error)
	List(ctx context.Context, f incoming.Filter) ([]incoming.Document, error)
}

// IncomingPayments records, books and deletes an incoming document's
// payment through the incoming use case, in matching's transaction: the
// document's rules apply and it records the payment's events.
type IncomingPayments interface {
	AddPaymentInTx(ctx context.Context, p *incoming.Payment) error
	BookPaymentInTx(ctx context.Context, p incoming.Payment) error
	DeletePaymentInTx(ctx context.Context, documentID, paymentID string) error
}

// WithMatching gives the service what it needs to match transactions;
// without it imported transactions are left unmatched.
func (s *Service) WithMatching(m banking.MatchRepository, inv Invoices, pays InvoicePayments, inc Incoming, incPays IncomingPayments) *Service {
	s.match, s.invoices, s.invoicePays, s.incoming, s.incomingPays = m, inv, pays, inc, incPays
	return s
}

// Matches is what a transaction is matched with.
type Matches struct {
	Transaction banking.Transaction
	Payments    []banking.LinkedPayment
	Allocations []banking.Allocation
	// BookedOn is the first open day when the transaction's date is in a
	// closed year or a filed VAT period: a match (or undoing one) is
	// booked on that day, its payment keeping the transaction's date.
	// Nil on an open day.
	BookedOn *time.Time
}

// Suggestions are what a transaction might be matched with.
type Suggestions struct {
	Documents  []banking.Suggestion
	Categories []banking.CategoryUse
	// Rule is the shop's rule that fits, nil when none does.
	Rule *banking.Rule
	// Providers are the payment provider accounts a payout could come
	// from, for money coming in.
	Providers []banking.Account
	// Batches are downloaded payment batches one debit could pay at once.
	Batches []banking.PaymentBatch
}

// Payout is what a payout from a provider account covers: the orders
// paid through it since its previous payout.
type Payout struct {
	From       *time.Time
	To         time.Time
	Orders     []banking.ProviderOrder
	GrossMinor int64
	// FeeMinor is the gross the orders came to less what was paid out;
	// what the provider likely kept.
	FeeMinor int64
	// Detail says whether FeeMinor is an estimate or there is no fee
	// detail (no orders explain the payout).
	Detail banking.FeeDetail
}

// suggestionsShown bounds the document suggestions.
const suggestionsShown = 8

// matchNew matches newly added transactions that can be matched beyond
// doubt: a provider payout that has no bank row yet (matchArrivedPayouts),
// a sales invoice's RF reference with its exact open balance, or one of
// the shop's rules set to apply by itself. For the rest it
// proposes the document one clearly pays, for the shop to confirm.
func (s *Service) matchNew(ctx context.Context, a banking.Account, added []banking.Transaction) error {
	if s.match == nil || len(added) == 0 {
		return nil
	}
	// A provider's payout that came in is a transfer from the provider:
	// the payout report may have been read before the statement.
	payouts, err := s.matchArrivedPayouts(ctx, a, added)
	if err != nil {
		return err
	}
	if len(payouts) > 0 {
		var left []banking.Transaction
		for _, t := range added {
			if !payouts[t.ID] {
				left = append(left, t)
			}
		}
		added = left
	}
	rules, err := s.match.ListRules(ctx)
	if err != nil {
		return err
	}
	var cands []banking.Candidate
	loaded := false
	var rest []banking.Transaction
	for _, t := range added {
		if t.AmountMinor > 0 && len(banking.FindRFs(t.Description+" "+t.BankReference)) > 0 {
			if !loaded {
				if cands, err = s.invoiceCandidates(ctx, a.Currency); err != nil {
					return err
				}
				loaded = true
			}
			if c := banking.AutoMatch(t, cands); c != nil {
				if err := s.payInvoice(ctx, t, c.ID, c.OpenMinor, banking.ViaAuto); err != nil {
					return err
				}
				for i := range cands {
					if cands[i].ID == c.ID {
						cands[i].OpenMinor = 0
					}
				}
				continue
			}
		}
		r := banking.FirstRule(rules, t)
		if r == nil || !r.Auto {
			rest = append(rest, t)
			continue
		}
		in := banking.AllocationInput{AmountMinor: t.AmountMinor, LedgerAccountID: r.LedgerAccountID, CounterAccountID: r.CounterAccountID}
		if err := s.allocate(ctx, t, in, banking.ViaRule, &r.ID); err != nil {
			return err
		}
	}
	return s.proposeNew(ctx, a, rest)
}

func (s *Service) invoiceCandidates(ctx context.Context, currency string) ([]banking.Candidate, error) {
	list, err := s.invoices.List(ctx, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true, Unlimited: true})
	if err != nil {
		return nil, err
	}
	today := s.now().UTC()
	var ids []string
	for _, inv := range list {
		if inv.CustomerID != nil {
			ids = append(ids, *inv.CustomerID)
		}
	}
	ibans, err := s.match.CustomerIBANs(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []banking.Candidate
	for _, inv := range list {
		open := inv.Settlement(today).Balance
		if open == 0 || (currency != "" && inv.Currency != currency) {
			continue
		}
		out = append(out, invoiceCandidate(inv, open, ibans))
	}
	return out, nil
}

// invoiceCandidate is inv as a candidate with open its balance; a
// negative balance is money the customer is owed back.
func invoiceCandidate(inv invoices.Invoice, open int64, ibans map[string]string) banking.Candidate {
	c := banking.Candidate{Kind: banking.TargetInvoice, ID: inv.ID, Number: inv.Number, Reference: inv.Reference,
		OpenMinor: abs(open), Refund: open < 0, Currency: inv.Currency, DueDate: inv.DueDate, Date: inv.IssueDate, PartyName: inv.BillTo.Name}
	if rf, ok := invoices.RFReference(inv.Number); ok {
		c.RF = rf
	}
	if inv.CustomerID != nil {
		c.PartyIBAN = ibans[*inv.CustomerID]
	}
	return c
}

func (s *Service) incomingCandidates(ctx context.Context, currency string) ([]banking.Candidate, error) {
	list, err := s.incoming.List(ctx, incoming.Filter{Status: incoming.Booked})
	if err != nil {
		return nil, err
	}
	today := s.now().UTC()
	var ids []string
	for _, d := range list {
		if d.SupplierID != nil {
			ids = append(ids, *d.SupplierID)
		}
	}
	ibans, err := s.match.SupplierIBANs(ctx, ids)
	if err != nil {
		return nil, err
	}
	inBatch, err := s.batchItemsByDocument(ctx)
	if err != nil {
		return nil, err
	}
	var out []banking.Candidate
	for _, d := range list {
		if !d.Kind.Payable() {
			continue
		}
		open := d.Settlement(today).Balance
		if open == 0 || (currency != "" && d.Currency != currency) {
			continue
		}
		out = append(out, incomingCandidate(d, open, ibans, inBatch))
	}
	return out, nil
}

// incomingCandidate is d as a candidate with open its balance; a negative
// balance is money the supplier owes back.
func incomingCandidate(d incoming.Document, open int64, ibans map[string]string, inBatch map[string]banking.OpenBatchItem) banking.Candidate {
	c := banking.Candidate{Kind: banking.TargetIncoming, ID: d.ID, Reference: d.Reference, OpenMinor: abs(open), Refund: open < 0,
		Currency: d.Currency, DueDate: d.DueDate, Date: d.DocumentDate, PartyName: d.SupplierName}
	if d.SupplierID != nil {
		c.PartyIBAN = ibans[*d.SupplierID]
	}
	if it, ok := inBatch[d.ID]; ok && open > 0 {
		c.Batch = &banking.CandidateBatch{BatchID: it.BatchID, ItemID: it.ItemID, ItemAmount: it.Open, ExecutionDate: it.ExecutionDate}
		if c.PartyIBAN == "" {
			c.PartyIBAN = it.CreditorIBAN
		}
	}
	return c
}

// batchItemsByDocument are the open items of downloaded payment batches,
// by document; empty without batches.
func (s *Service) batchItemsByDocument(ctx context.Context) (map[string]banking.OpenBatchItem, error) {
	out := map[string]banking.OpenBatchItem{}
	if s.batches == nil {
		return out, nil
	}
	items, err := s.batches.OpenItems(ctx, nil)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Exported {
			if _, seen := out[it.DocumentID]; !seen {
				out[it.DocumentID] = it
			}
		}
	}
	return out, nil
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// direction is +1 for money in, -1 for money out.
func direction(t banking.Transaction) int64 {
	if t.AmountMinor < 0 {
		return -1
	}
	return 1
}

// payInvoice records a payment of a sales invoice made from t; amount is
// how much, positive. Money in pays what the customer owes; money out
// refunds what the customer is owed (a negative payment).
func (s *Service) payInvoice(ctx context.Context, t banking.Transaction, invoiceID string, amount int64, via banking.Via) error {
	dir := direction(t)
	if err := banking.CheckLink(t.AmountMinor, t.LinkedMinor, dir*amount); err != nil {
		return err
	}
	inv, err := s.invoices.Get(ctx, invoiceID)
	if err != nil {
		return err
	}
	if inv.IsCreditNote() {
		return banking.ErrTargetNotOpen
	}
	a, err := s.repo.GetAccount(ctx, t.AccountID)
	if err != nil {
		return err
	}
	// The payment recorded already (by an import, typed in) that waits
	// for this transaction: matched, not recorded twice.
	if p, ok := waitingFor(inv.Payments, invoicePayment, t.BookingDate, dir*amount); ok {
		if inv.Currency != a.Currency {
			return banking.ErrCurrencyDiffers
		}
		p.BankTransactionID, p.BankLink = &t.ID, string(via)
		if err := s.invoicePays.BookPaymentInTx(ctx, p); err != nil {
			return err
		}
		return s.matchedWaiting(ctx, t, banking.TargetInvoice, inv.ID, via, dir*amount)
	}
	if err := sameWay(inv.Settlement(s.now().UTC()).Balance, dir); err != nil {
		return err
	}
	if inv.Currency != a.Currency {
		return banking.ErrCurrencyDiffers
	}
	today, err := s.today(ctx)
	if err != nil {
		return err
	}
	p, err := inv.NewPayment(t.BookingDate, dir*amount, "", today)
	if err != nil {
		return err
	}
	p.BankTransactionID, p.BankLink, p.CreatedAt = &t.ID, string(via), today
	if err := s.invoicePays.AddPaymentInTx(ctx, &p); err != nil {
		return err
	}
	if err := s.dropProposals(ctx, t.ID, banking.TargetInvoice, inv.ID); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankTransactionMatched, t.ID, eventrecord.Data{
		"target": string(banking.TargetInvoice), "via": string(via), "amount_minor_units": dir * amount,
	})
}

func invoicePayment(p invoices.Payment) paydedupe.Payment {
	return paydedupe.Payment{ID: p.ID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor}
}

func incomingPayment(p incoming.Payment) paydedupe.Payment {
	return paydedupe.Payment{ID: p.ID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor}
}

// waitingFor is the document's payment of amount, dated at most
// paydedupe.WindowDays from on (the nearest), that waits for its bank
// transaction (neither matched nor booked on an account): the payment a
// transaction pays, recorded before it came in.
func waitingFor[P interface{ Waiting() bool }](payments []P, view func(P) paydedupe.Payment, on time.Time, amount int64) (P, bool) {
	var waiting []P
	var stored []paydedupe.Payment
	for _, p := range payments {
		if p.Waiting() {
			waiting = append(waiting, p)
			stored = append(stored, view(p))
		}
	}
	m := paydedupe.MatchExisting(stored, []paydedupe.Candidate{{PaidOn: on, AmountMinor: amount}})
	if len(m) == 0 {
		var none P
		return none, false
	}
	for i, p := range stored {
		if p.ID == m[0].ID {
			return waiting[i], true
		}
	}
	var none P
	return none, false
}

// matchedWaiting records a waiting payment matched with transaction t
// (linked, with t's sign), booked by its use case: drops the proposals
// for it and records t's matched event.
func (s *Service) matchedWaiting(ctx context.Context, t banking.Transaction, kind banking.Target, documentID string, via banking.Via, linked int64) error {
	if err := s.dropProposals(ctx, t.ID, kind, documentID); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankTransactionMatched, t.ID, eventrecord.Data{
		"target": string(kind), "via": string(via), "amount_minor_units": linked,
	})
}

// sameWay checks that a document's balance (what is owed to the shop, or
// by it for an incoming document seen from the supplier) goes the way of
// the money: dir +1 needs a positive balance, -1 a negative one.
func sameWay(balance, dir int64) error {
	switch {
	case balance == 0:
		return banking.ErrTargetNotOpen
	case (balance > 0) != (dir > 0):
		return banking.ErrLinkSign
	}
	return nil
}

// payIncoming records a payment of an incoming document made from t;
// amount is how much, positive. Money out pays what the shop owes; money
// in is the supplier's refund (a negative payment). itemID is the payment
// batch item it pays; nil finds the document's downloaded batch item of
// just this amount, if any.
func (s *Service) payIncoming(ctx context.Context, t banking.Transaction, documentID string, amount int64, via banking.Via, itemID *string) error {
	dir := direction(t)
	if err := banking.CheckLink(t.AmountMinor, t.LinkedMinor, dir*amount); err != nil {
		return err
	}
	d, err := s.incoming.Get(ctx, documentID)
	if err != nil {
		return err
	}
	// The payment recorded already (by an import, typed in) that waits
	// for this transaction: matched, not recorded twice.
	if p, ok := waitingFor(d.Payments, incomingPayment, t.BookingDate, -dir*amount); ok {
		a, err := s.repo.GetAccount(ctx, t.AccountID)
		if err != nil {
			return err
		}
		if d.Currency != a.Currency {
			return banking.ErrCurrencyDiffers
		}
		p.BankTransactionID, p.BankLink = &t.ID, string(via)
		if err := s.incomingPays.BookPaymentInTx(ctx, p); err != nil {
			return err
		}
		return s.matchedWaiting(ctx, t, banking.TargetIncoming, d.ID, via, dir*amount)
	}
	if err := sameWay(d.Settlement(s.now().UTC()).Balance, -dir); err != nil {
		return err
	}
	if itemID == nil && dir < 0 {
		items, err := s.batchItemsByDocument(ctx)
		if err != nil {
			return err
		}
		if it, ok := items[documentID]; ok && it.Open == amount {
			itemID = &it.ItemID
		}
	}
	a, err := s.repo.GetAccount(ctx, t.AccountID)
	if err != nil {
		return err
	}
	if d.Currency != a.Currency {
		return banking.ErrCurrencyDiffers
	}
	today, err := s.today(ctx)
	if err != nil {
		return err
	}
	p, err := d.NewPayment(t.BookingDate, -dir*amount, "", today)
	if err != nil {
		return err
	}
	p.BankTransactionID, p.BankLink, p.BatchItemID, p.CreatedAt = &t.ID, string(via), itemID, today
	if err := s.incomingPays.AddPaymentInTx(ctx, &p); err != nil {
		return err
	}
	if err := s.dropProposals(ctx, t.ID, banking.TargetIncoming, d.ID); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankTransactionMatched, t.ID, eventrecord.Data{
		"target": string(banking.TargetIncoming), "via": string(via), "amount_minor_units": dir * amount,
	})
}

func (s *Service) allocate(ctx context.Context, t banking.Transaction, in banking.AllocationInput, via banking.Via, ruleID *string) error {
	a, err := banking.NewAllocation(t, t.LinkedMinor, in, via, ruleID)
	if err != nil {
		return err
	}
	if u := tenant.UserIDFromContext(ctx); u != "" && via == banking.ViaManual {
		a.CreatedBy = &u
	}
	a.CreatedAt = s.now().UTC()
	if err := s.match.AddAllocation(ctx, a); err != nil {
		return err
	}
	if err := s.dropProposals(ctx, t.ID, "", ""); err != nil {
		return err
	}
	target := "category"
	if a.CounterAccountID != nil {
		target = "transfer"
	}
	return eventrecord.Record(ctx, s.outbox, events.BankTransactionMatched, t.ID, eventrecord.Data{
		"target": target, "via": string(via), "amount_minor_units": a.AmountMinor,
	})
}

// GetMatches reads what a transaction is matched with.
func (s *Service) GetMatches(ctx context.Context, transactionID string) (*Matches, error) {
	var out *Matches
	err := s.run(ctx, "getBankMatches", func(ctx context.Context) error {
		var err error
		out, err = s.matches(ctx, transactionID)
		return err
	})
	return out, err
}

func (s *Service) matches(ctx context.Context, transactionID string) (*Matches, error) {
	t, err := s.repo.GetTransaction(ctx, transactionID)
	if err != nil {
		return nil, err
	}
	pays, err := s.match.Payments(ctx, transactionID)
	if err != nil {
		return nil, err
	}
	allocs, err := s.match.Allocations(ctx, transactionID)
	if err != nil {
		return nil, err
	}
	booked, err := s.bookedOn(ctx)
	if err != nil {
		return nil, err
	}
	return &Matches{Transaction: *t, Payments: pays, Allocations: allocs, BookedOn: booked(t.BookingDate)}, nil
}

// Suggest lists what a transaction might be matched with.
func (s *Service) Suggest(ctx context.Context, transactionID string) (*Suggestions, error) {
	out := &Suggestions{}
	err := s.run(ctx, "suggestBankMatches", func(ctx context.Context) error {
		t, err := s.repo.GetTransaction(ctx, transactionID)
		if err != nil {
			return err
		}
		a, err := s.repo.GetAccount(ctx, t.AccountID)
		if err != nil {
			return err
		}
		// Both kinds: money in can also be a supplier's refund, money out
		// a refund to a customer.
		cands, err := s.invoiceCandidates(ctx, a.Currency)
		if err != nil {
			return err
		}
		incomingCands, err := s.incomingCandidates(ctx, a.Currency)
		if err != nil {
			return err
		}
		cands = append(cands, incomingCands...)
		if s.batches != nil && t.OpenMinor() < 0 {
			batches, err := s.batches.ListBatches(ctx)
			if err != nil {
				return err
			}
			out.Batches = banking.SuggestBatches(*t, batches)
		}
		// What is still open of the transaction is what can be matched.
		open := *t
		open.AmountMinor = t.OpenMinor()
		if open.AmountMinor != 0 {
			out.Documents = banking.Suggest(open, cands, suggestionsShown)
		}
		if out.Categories, err = s.match.CategoriesUsed(ctx, t.CounterpartyIBAN, t.CounterpartyName, 3); err != nil {
			return err
		}
		rules, err := s.match.ListRules(ctx)
		if err != nil {
			return err
		}
		out.Rule = banking.FirstRule(rules, *t)
		if t.AmountMinor > 0 {
			accounts, err := s.repo.ListAccounts(ctx)
			if err != nil {
				return err
			}
			for _, acc := range accounts {
				if acc.Kind == banking.KindPaymentProvider && acc.Active && acc.ID != t.AccountID && acc.Currency == a.Currency {
					out.Providers = append(out.Providers, acc.Account)
				}
			}
		}
		return nil
	})
	return out, err
}

// LinkInput is a match asked for: a sales invoice, an incoming document,
// a category or another account, and how much (0 is as much as fits).
type LinkInput struct {
	InvoiceID        string
	IncomingID       string
	LedgerAccountID  *string
	CounterAccountID *string
	AmountMinor      int64
	Note             string
	// PaymentID is, with InvoiceID or IncomingID, the document's payment
	// typed in by hand that waits for its bank transaction: it is linked
	// to the transaction (for its own amount) instead of a payment added.
	PaymentID string
}

// Link matches (part of) a transaction by hand and returns its matches.
func (s *Service) Link(ctx context.Context, transactionID string, in LinkInput) (*Matches, error) {
	var out *Matches
	err := s.run(ctx, "linkBankTransaction", func(ctx context.Context) error {
		t, err := s.match.LockTransaction(ctx, transactionID)
		if err != nil {
			return err
		}
		open := t.OpenMinor()
		switch {
		case in.PaymentID != "" && in.InvoiceID != "":
			err = s.linkWaitingInvoicePayment(ctx, *t, in.InvoiceID, in.PaymentID)
		case in.PaymentID != "" && in.IncomingID != "":
			err = s.linkWaitingIncomingPayment(ctx, *t, in.IncomingID, in.PaymentID)
		case in.InvoiceID != "":
			amount := in.AmountMinor
			if amount == 0 {
				amount, err = s.fit(ctx, open, banking.TargetInvoice, in.InvoiceID)
				if err != nil {
					return err
				}
			}
			err = s.payInvoice(ctx, *t, in.InvoiceID, amount, banking.ViaManual)
		case in.IncomingID != "":
			amount := in.AmountMinor
			if amount == 0 {
				amount, err = s.fit(ctx, open, banking.TargetIncoming, in.IncomingID)
				if err != nil {
					return err
				}
			}
			err = s.payIncoming(ctx, *t, in.IncomingID, amount, banking.ViaManual, nil)
		default:
			amount := in.AmountMinor
			if amount == 0 {
				amount = open
			}
			err = s.allocate(ctx, *t, banking.AllocationInput{AmountMinor: amount, LedgerAccountID: in.LedgerAccountID,
				CounterAccountID: in.CounterAccountID, Note: in.Note}, banking.ViaManual, nil)
		}
		if err != nil {
			return err
		}
		out, err = s.matches(ctx, transactionID)
		return err
	})
	return out, err
}

// MatchRecorded matches a transaction with a payment recorded before it
// came in -- one of amount on paidOn of the document that waits for its
// bank transaction -- instead of recording the payment twice: the payment
// then posts with the transaction. ok is false when no such payment
// waits.
func (s *Service) MatchRecorded(ctx context.Context, transactionID string, kind banking.Target, documentID string, paidOn time.Time,
	amount int64) (bool, error) {
	ok := false
	err := s.run(ctx, "matchRecordedPayment", func(ctx context.Context) error {
		t, err := s.match.LockTransaction(ctx, transactionID)
		if err != nil {
			return err
		}
		a, err := s.repo.GetAccount(ctx, t.AccountID)
		if err != nil {
			return err
		}
		var linked int64
		switch kind {
		case banking.TargetInvoice:
			inv, err := s.invoices.Get(ctx, documentID)
			if err != nil {
				return err
			}
			p, found := inv.WaitingPayment(paidOn, amount)
			if !found {
				return nil
			}
			if inv.Currency != a.Currency {
				return banking.ErrCurrencyDiffers
			}
			linked = p.AmountMinor
			if err := banking.CheckLink(t.AmountMinor, t.LinkedMinor, linked); err != nil {
				return err
			}
			p.BankTransactionID, p.BankLink = &t.ID, string(banking.ViaAuto)
			if err := s.invoicePays.BookPaymentInTx(ctx, p); err != nil {
				return err
			}
		case banking.TargetIncoming:
			d, err := s.incoming.Get(ctx, documentID)
			if err != nil {
				return err
			}
			p, found := d.WaitingPayment(paidOn, amount)
			if !found {
				return nil
			}
			if d.Currency != a.Currency {
				return banking.ErrCurrencyDiffers
			}
			linked = -p.AmountMinor
			if err := banking.CheckLink(t.AmountMinor, t.LinkedMinor, linked); err != nil {
				return err
			}
			p.BankTransactionID, p.BankLink = &t.ID, string(banking.ViaAuto)
			if err := s.incomingPays.BookPaymentInTx(ctx, p); err != nil {
				return err
			}
		default:
			return banking.ErrLinkNotFound
		}
		ok = true
		if err := s.dropProposals(ctx, t.ID, kind, documentID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankTransactionMatched, t.ID, eventrecord.Data{
			"target": string(kind), "via": string(banking.ViaAuto), "amount_minor_units": linked,
		})
	})
	return ok, err
}

// fit is how much of open (what is still open of the transaction, with
// its sign) a document can take: its open balance, at most open, as a
// positive amount. The document's balance must go the money's way.
func (s *Service) fit(ctx context.Context, open int64, kind banking.Target, id string) (int64, error) {
	if open == 0 {
		return 0, banking.ErrLinkTooMuch
	}
	dir := int64(1)
	if open < 0 {
		dir = -1
	}
	today := s.now().UTC()
	var balance int64
	if kind == banking.TargetInvoice {
		inv, err := s.invoices.Get(ctx, id)
		if err != nil {
			return 0, err
		}
		balance = inv.Settlement(today).Balance
	} else {
		d, err := s.incoming.Get(ctx, id)
		if err != nil {
			return 0, err
		}
		balance = d.Settlement(today).Balance
	}
	if kind == banking.TargetIncoming {
		balance = -balance
	}
	if err := sameWay(balance, dir); err != nil {
		return 0, err
	}
	return min(abs(balance), abs(open)), nil
}

// UnlinkInput names one match to undo: a payment (with its kind) or an
// allocation.
type UnlinkInput struct {
	PaymentID    string
	AllocationID string
}

// Unlink undoes one match of a transaction; a payment it made is deleted.
func (s *Service) Unlink(ctx context.Context, transactionID string, in UnlinkInput) (*Matches, error) {
	var out *Matches
	err := s.run(ctx, "unlinkBankTransaction", func(ctx context.Context) error {
		t, err := s.match.LockTransaction(ctx, transactionID)
		if err != nil {
			return err
		}
		if t.PayoutOf != nil {
			return banking.ErrPayoutFeePart
		}
		target, amount := "", int64(0)
		if in.AllocationID != "" {
			allocs, err := s.match.Allocations(ctx, transactionID)
			if err != nil {
				return err
			}
			for _, a := range allocs {
				if a.ID == in.AllocationID {
					target, amount = "category", a.AmountMinor
					if a.CounterAccountID != nil {
						target = "transfer"
					}
				}
			}
			if target == "" {
				return banking.ErrLinkNotFound
			}
			if err := s.match.DeleteAllocation(ctx, transactionID, in.AllocationID); err != nil {
				return err
			}
			if target == "transfer" {
				if err := s.dropPayoutFee(ctx, transactionID); err != nil {
					return err
				}
			}
		} else {
			pays, err := s.match.Payments(ctx, transactionID)
			if err != nil {
				return err
			}
			var found *banking.LinkedPayment
			for i := range pays {
				if pays[i].PaymentID == in.PaymentID {
					found = &pays[i]
				}
			}
			if found == nil {
				return banking.ErrLinkNotFound
			}
			target, amount = string(found.Kind), found.AmountMinor
			if found.Kind == banking.TargetInvoice {
				err = s.invoicePays.DeletePaymentInTx(ctx, found.TargetID, found.PaymentID)
			} else {
				err = s.incomingPays.DeletePaymentInTx(ctx, found.TargetID, found.PaymentID)
			}
			if err != nil {
				return err
			}
		}
		if err := eventrecord.Record(ctx, s.outbox, events.BankTransactionUnmatched, transactionID, eventrecord.Data{
			"target": target, "amount_minor_units": amount,
		}); err != nil {
			return err
		}
		out, err = s.matches(ctx, transactionID)
		return err
	})
	return out, err
}

// GetPayout tells what a payout from a provider account covers: the
// orders paid through it after its previous payout, up to this one.
func (s *Service) GetPayout(ctx context.Context, transactionID, providerAccountID string) (*Payout, error) {
	var out *Payout
	err := s.run(ctx, "getBankPayout", func(ctx context.Context) error {
		t, err := s.repo.GetTransaction(ctx, transactionID)
		if err != nil {
			return err
		}
		po, _, err := s.payoutOrders(ctx, t, providerAccountID)
		if err != nil {
			return err
		}
		out = po
		out.Detail = banking.FeeUnknown
		if split, err := banking.SplitPayout(po.GrossMinor, len(po.Orders), t.AmountMinor, nil); err == nil {
			out.FeeMinor, out.Detail = split.FeeMinor, split.Detail
		}
		return nil
	})
	return out, err
}

// PaidLinks tells which bank transaction made each of the payments.
func (s *Service) PaidLinks(ctx context.Context, paymentIDs []string) ([]banking.PaidLink, error) {
	var out []banking.PaidLink
	err := s.run(ctx, "bankPaidLinks", func(ctx context.Context) error {
		var err error
		out, err = s.match.PaidLinks(ctx, paymentIDs)
		return err
	})
	return out, err
}

// ListRules lists the shop's matching rules in the order they are tried.
func (s *Service) ListRules(ctx context.Context) ([]banking.Rule, error) {
	var out []banking.Rule
	err := s.run(ctx, "listBankRules", func(ctx context.Context) error {
		var err error
		out, err = s.match.ListRules(ctx)
		return err
	})
	return out, err
}

func (s *Service) CreateRule(ctx context.Context, in banking.RuleInput) (*banking.Rule, error) {
	var out *banking.Rule
	err := s.run(ctx, "createBankRule", func(ctx context.Context) error {
		r, err := banking.NewRule(tenant.IDFromContext(ctx), in, s.now().UTC())
		if err != nil {
			return err
		}
		if err := s.match.CreateRule(ctx, r); err != nil {
			return err
		}
		out = r
		return eventrecord.Record(ctx, s.outbox, events.BankRuleCreated, r.ID, eventrecord.Data{"auto": r.Auto})
	})
	return out, err
}

func (s *Service) UpdateRule(ctx context.Context, id string, in banking.RuleInput) (*banking.Rule, error) {
	var out *banking.Rule
	err := s.run(ctx, "updateBankRule", func(ctx context.Context) error {
		r, err := s.match.GetRule(ctx, id)
		if err != nil {
			return err
		}
		if err := r.Revise(in, s.now().UTC()); err != nil {
			return err
		}
		if err := s.match.UpdateRule(ctx, r); err != nil {
			return err
		}
		out = r
		return eventrecord.Record(ctx, s.outbox, events.BankRuleUpdated, r.ID, eventrecord.Data{"auto": r.Auto, "active": r.Active})
	})
	return out, err
}

func (s *Service) DeleteRule(ctx context.Context, id string) error {
	return s.run(ctx, "deleteBankRule", func(ctx context.Context) error {
		if err := s.match.DeleteRule(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankRuleDeleted, id, eventrecord.Data{})
	})
}
