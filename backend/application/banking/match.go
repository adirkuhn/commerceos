package banking

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Invoices is what matching needs of the sales invoices.
type Invoices interface {
	Get(ctx context.Context, id string) (*invoices.Invoice, error)
	List(ctx context.Context, f invoices.Filter) ([]invoices.Invoice, error)
	AddPayment(ctx context.Context, p *invoices.Payment) error
	DeletePayment(ctx context.Context, invoiceID, paymentID string) error
}

// Incoming is what matching needs of the incoming documents.
type Incoming interface {
	Get(ctx context.Context, id string) (*incoming.Document, error)
	List(ctx context.Context, f incoming.Filter) ([]incoming.Document, error)
	AddPayment(ctx context.Context, p *incoming.Payment) error
	DeletePayment(ctx context.Context, documentID, paymentID string) error
}

// WithMatching gives the service what it needs to match transactions;
// without it imported transactions are left unmatched.
func (s *Service) WithMatching(m banking.MatchRepository, inv Invoices, inc Incoming) *Service {
	s.match, s.invoices, s.incoming = m, inv, inc
	return s
}

// Matches is what a transaction is matched with.
type Matches struct {
	Transaction banking.Transaction
	Payments    []banking.LinkedPayment
	Allocations []banking.Allocation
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
}

// suggestionsShown bounds the document suggestions.
const suggestionsShown = 8

// matchNew matches newly added transactions that can be matched beyond
// doubt: a sales invoice's RF reference with its exact open balance, or
// one of the shop's rules set to apply by itself.
func (s *Service) matchNew(ctx context.Context, a banking.Account, added []banking.Transaction) error {
	if s.match == nil || len(added) == 0 {
		return nil
	}
	rules, err := s.match.ListRules(ctx)
	if err != nil {
		return err
	}
	var cands []banking.Candidate
	loaded := false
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
			continue
		}
		in := banking.AllocationInput{AmountMinor: t.AmountMinor, LedgerAccountID: r.LedgerAccountID, CounterAccountID: r.CounterAccountID}
		if err := s.allocate(ctx, t, in, banking.ViaRule, &r.ID); err != nil {
			return err
		}
	}
	return nil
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
		if open <= 0 || (currency != "" && inv.Currency != currency) {
			continue
		}
		c := banking.Candidate{Kind: banking.TargetInvoice, ID: inv.ID, Number: inv.Number, Reference: inv.Reference,
			OpenMinor: open, Currency: inv.Currency, DueDate: inv.DueDate, PartyName: inv.BillTo.Name}
		if rf, ok := invoices.RFReference(inv.Number); ok {
			c.RF = rf
		}
		if inv.CustomerID != nil {
			c.PartyIBAN = ibans[*inv.CustomerID]
		}
		out = append(out, c)
	}
	return out, nil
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
	var out []banking.Candidate
	for _, d := range list {
		if !d.Kind.Payable() {
			continue
		}
		open := d.Settlement(today).Balance
		if open <= 0 || (currency != "" && d.Currency != currency) {
			continue
		}
		c := banking.Candidate{Kind: banking.TargetIncoming, ID: d.ID, Reference: d.Reference, OpenMinor: open,
			Currency: d.Currency, DueDate: d.DueDate, PartyName: d.SupplierName}
		if d.SupplierID != nil {
			c.PartyIBAN = ibans[*d.SupplierID]
		}
		out = append(out, c)
	}
	return out, nil
}

// payInvoice records a payment of a sales invoice made from t; amount is
// what it pays, positive.
func (s *Service) payInvoice(ctx context.Context, t banking.Transaction, invoiceID string, amount int64, via banking.Via) error {
	if err := banking.CheckLink(t.AmountMinor, t.LinkedMinor, amount); err != nil {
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
	if inv.Currency != a.Currency {
		return banking.ErrCurrencyDiffers
	}
	today := s.now().UTC()
	p, err := inv.NewPayment(t.BookingDate, amount, "", today)
	if err != nil {
		return err
	}
	p.BankTransactionID, p.BankLink, p.CreatedAt = &t.ID, string(via), today
	if err := s.invoices.AddPayment(ctx, &p); err != nil {
		return err
	}
	if err := eventrecord.Record(ctx, s.outbox, events.InvoicePaymentRecorded, p.ID, eventrecord.Data{
		"invoice_id": inv.ID, "amount_minor_units": p.AmountMinor, "currency": inv.Currency,
		"paid_on": p.PaidOn.Format(time.DateOnly), "balance_minor_units": inv.Settlement(today).Balance - p.AmountMinor,
	}); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankTransactionMatched, t.ID, eventrecord.Data{
		"target": string(banking.TargetInvoice), "via": string(via), "amount_minor_units": amount,
	})
}

// payIncoming records a payment of an incoming document made from t;
// amount is what it pays, positive.
func (s *Service) payIncoming(ctx context.Context, t banking.Transaction, documentID string, amount int64, via banking.Via) error {
	if err := banking.CheckLink(t.AmountMinor, t.LinkedMinor, -amount); err != nil {
		return err
	}
	d, err := s.incoming.Get(ctx, documentID)
	if err != nil {
		return err
	}
	a, err := s.repo.GetAccount(ctx, t.AccountID)
	if err != nil {
		return err
	}
	if d.Currency != a.Currency {
		return banking.ErrCurrencyDiffers
	}
	today := s.now().UTC()
	p, err := d.NewPayment(t.BookingDate, amount, "", today)
	if err != nil {
		return err
	}
	p.BankTransactionID, p.BankLink, p.CreatedAt = &t.ID, string(via), today
	if err := s.incoming.AddPayment(ctx, &p); err != nil {
		return err
	}
	if err := eventrecord.Record(ctx, s.outbox, events.IncomingPaymentRecorded, p.ID, eventrecord.Data{
		"document_id": d.ID, "amount_minor_units": p.AmountMinor, "currency": d.Currency,
		"paid_on": p.PaidOn.Format(time.DateOnly), "balance_minor_units": d.Settlement(today).Balance - p.AmountMinor,
	}); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankTransactionMatched, t.ID, eventrecord.Data{
		"target": string(banking.TargetIncoming), "via": string(via), "amount_minor_units": -amount,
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
	return &Matches{Transaction: *t, Payments: pays, Allocations: allocs}, nil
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
		var cands []banking.Candidate
		if t.AmountMinor > 0 {
			cands, err = s.invoiceCandidates(ctx, a.Currency)
		} else {
			cands, err = s.incomingCandidates(ctx, a.Currency)
		}
		if err != nil {
			return err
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
				amount, err = s.fit(ctx, -open, banking.TargetIncoming, in.IncomingID)
				if err != nil {
					return err
				}
			}
			err = s.payIncoming(ctx, *t, in.IncomingID, amount, banking.ViaManual)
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

// fit is how much of open (positive, in the document's direction) a
// document can take: its open balance, at most open.
func (s *Service) fit(ctx context.Context, open int64, kind banking.Target, id string) (int64, error) {
	if open <= 0 {
		return 0, banking.ErrLinkSign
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
	if balance <= 0 {
		return 0, banking.ErrTargetNotOpen
	}
	return min(balance, open), nil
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
		if _, err := s.match.LockTransaction(ctx, transactionID); err != nil {
			return err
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
				err = s.invoices.DeletePayment(ctx, found.TargetID, found.PaymentID)
				if err == nil {
					err = eventrecord.Record(ctx, s.outbox, events.InvoicePaymentDeleted, found.PaymentID, eventrecord.Data{
						"invoice_id": found.TargetID, "amount_minor_units": found.AmountMinor})
				}
			} else {
				err = s.incoming.DeletePayment(ctx, found.TargetID, found.PaymentID)
				if err == nil {
					err = eventrecord.Record(ctx, s.outbox, events.IncomingPaymentDeleted, found.PaymentID, eventrecord.Data{
						"document_id": found.TargetID, "amount_minor_units": -found.AmountMinor})
				}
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
		var err error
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
		p, err := s.repo.GetAccount(ctx, providerAccountID)
		if err != nil {
			return err
		}
		if p.Kind != banking.KindPaymentProvider {
			return banking.ErrInvalidProvider
		}
		from, err := s.match.LastPayoutBefore(ctx, p.ID, t.ID, t.BookingDate)
		if err != nil {
			return err
		}
		orders, err := s.match.ProviderOrders(ctx, p.Account, from, t.BookingDate)
		if err != nil {
			return err
		}
		out = &Payout{From: from, To: t.BookingDate, Orders: orders}
		for _, o := range orders {
			out.GrossMinor += o.TotalMinor
		}
		if fee := out.GrossMinor - t.AmountMinor; fee > 0 && t.AmountMinor > 0 {
			out.FeeMinor = fee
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
