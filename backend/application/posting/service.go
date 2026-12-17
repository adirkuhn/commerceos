// Package posting keeps the journal in step with the shop's documents:
// each issued sales invoice, booked incoming document, payment typed in
// by hand and bank transaction is posted once, and posted again (after a
// reversal) when it changes or goes. It runs on the events of those
// documents, on a daily catch-up, and when the shop asks for one.
//
// A document that cannot be posted -- in another currency, or on a
// financial account without a ledger account -- is recorded as a posting
// problem the shop sees and can retry; Sync also returns the error so the
// event is retried and, failing that, dead-lettered.
package posting

import (
	"context"
	"errors"
	"fmt"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var ErrProblemNotFound = errs.New("POSTING_PROBLEM_NOT_FOUND", "posting problem not found")

// Poster posts and reverses entries (application/journal.Poster).
type Poster interface {
	Post(ctx context.Context, d journal.Draft) (*journal.Entry, error)
	Reverse(ctx context.Context, id string, date time.Time) (*journal.Entry, error)
	// Lock is how far the books are locked.
	Lock(ctx context.Context) (periods.Lock, error)
}

// Entries finds a document's postings (journal.Store).
type Entries interface {
	LatestBySource(ctx context.Context, sourceType, sourceID string) (*journal.Entry, error)
}

// Problem is a document that could not be posted.
type Problem struct {
	ID         string
	SourceType posting.SourceType
	SourceID   string
	// ParentID is what the document belongs to: the invoice or incoming
	// document of a payment, the financial account of a transaction.
	ParentID string
	// Label names the document: an invoice's number, a document's
	// reference, a transaction's counterparty.
	Label       string
	Code        string
	Attempts    int
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}

// Index finds the documents that post, and keeps their problems. Every
// call runs in the caller's tenant transaction.
type Index interface {
	// Lock holds the document until the transaction ends, so two syncs of
	// it cannot both post.
	Lock(ctx context.Context, t posting.SourceType, id string) error
	// IDs lists the documents of a kind that should be posted, oldest
	// first; changed narrows to those not looked at since they last
	// changed: never synced, touched since, or with a posting problem.
	IDs(ctx context.Context, t posting.SourceType, changed bool) ([]string, error)
	// BeforeBooks reports whether a document is dated before the day the
	// shop's books start; false when it is gone or the shop picked none.
	BeforeBooks(ctx context.Context, t posting.SourceType, id string) (bool, error)
	// MarkChecked notes that the document was just brought in line with
	// its postings, so a catch-up of changed documents skips it until it
	// changes again.
	MarkChecked(ctx context.Context, t posting.SourceType, id string) error
	// Posted lists the documents of a kind whose latest posting stands.
	Posted(ctx context.Context, t posting.SourceType) ([]string, error)
	// PaymentOwner is the invoice (or incoming document) a payment is on;
	// "" when the payment is gone.
	PaymentOwner(ctx context.Context, t posting.SourceType, paymentID string) (string, error)
	RecordProblem(ctx context.Context, t posting.SourceType, id, code string, at time.Time) (*Problem, error)
	ClearProblem(ctx context.Context, t posting.SourceType, id string) error
	ListProblems(ctx context.Context) ([]Problem, error)
	GetProblem(ctx context.Context, id string) (*Problem, error)
	// Tenants are the shops with a chart of accounts; run with RLS
	// bypassed.
	Tenants(ctx context.Context) ([]string, error)
}

// Invoices reads sales invoices (invoices.Repository).
type Invoices interface {
	Get(ctx context.Context, id string) (*invoices.Invoice, error)
}

// Documents reads incoming documents (incoming.Repository).
type Documents interface {
	Get(ctx context.Context, id string) (*incoming.Document, error)
}

// Bank reads transactions and their accounts (banking.Repository).
type Bank interface {
	GetTransaction(ctx context.Context, id string) (*banking.Transaction, error)
	GetAccount(ctx context.Context, id string) (*banking.Summary, error)
}

// Matches reads what a transaction is matched with
// (banking.MatchRepository).
type Matches interface {
	Allocations(ctx context.Context, transactionID string) ([]banking.Allocation, error)
	Payments(ctx context.Context, transactionID string) ([]banking.LinkedPayment, error)
}

// Chart lists the shop's ledger accounts (ledger.Repository).
type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
}

// Deps are what the service needs.
type Deps struct {
	DB        *gorm.DB
	Poster    Poster
	Entries   Entries
	Index     Index
	Chart     Chart
	Setups    ledger.SetupRepository
	Settings  settingsDomain.Repository
	Invoices  Invoices
	Documents Documents
	Bank      Bank
	Matches   Matches
	// VATCodes tell which purchase lines' VAT the shop owes itself; nil
	// books every line's VAT as charged by the supplier.
	VATCodes VATCodes
	// Stock reads stock movements and goods received; nil keeps stock out
	// of the books.
	Stock Stock
	// Assets reads fixed assets and their months; nil keeps them out of
	// the books.
	Assets Assets
	// Rates finds exchange rates for documents and accounts in another
	// currency; nil leaves them unposted (needing an exchange rate).
	Rates  Rates
	Outbox eventrecord.Enqueuer
	Now    func() time.Time
}

// Stock reads what the stock books post (repositories.StockBooksRepo).
type Stock interface {
	// From is the day the shop keeps stock in the books from; nil when it
	// does not.
	From(ctx context.Context) (*time.Time, error)
	// Movements are a day's stock movements, valued at cost.
	Movements(ctx context.Context, day time.Time) ([]posting.Movement, error)
	// Receipt is what the goods of a receiving record's purchase order
	// were received at from since on: received is false when none were
	// (then the invoice books as any other), only is false when the order
	// has more than one invoice.
	Receipt(ctx context.Context, receivingRecordID string, since time.Time) (value int64, received, only bool, err error)
	// DeliveryReceipt is what one delivery of a purchase order was
	// received at from since on: received is false when nothing was;
	// first is whether documentID is the first booked invoice for that
	// delivery (by document date, then when it was added).
	DeliveryReceipt(ctx context.Context, deliveryID, documentID string, since time.Time) (value int64, received, first bool, err error)
}

// Assets reads what fixed assets post (repositories.FixedAssetRepo).
type Assets interface {
	// Get errs with assets.ErrNotFound for an asset deleted or never made.
	Get(ctx context.Context, id string) (*assets.Asset, error)
	// Month is the asset and month a depreciation month's id stands for.
	Month(ctx context.Context, id string) (assetID string, month time.Time, ok bool, err error)
	// DueMonthIDs records the months written off by asOf and lists them.
	DueMonthIDs(ctx context.Context, tenantID string, asOf time.Time) ([]string, error)
	// LineAccount is the account a purchase line was posted on ("" for
	// suspense) and whether its document is booked.
	LineAccount(ctx context.Context, line assets.FromLine) (account string, booked bool, err error)
}

// VATCodes lists the shop's VAT codes (vat.Repository).
type VATCodes interface {
	List(ctx context.Context) ([]vat.Code, error)
}

// selfAssessed are the ids of the codes whose VAT the shop owes itself.
func (s *Service) selfAssessed(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if s.d.VATCodes == nil {
		return out, nil
	}
	codes, err := s.d.VATCodes.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range codes {
		if vatreturn.SelfAssessed(c.Boxes) {
			out[c.ID] = true
		}
	}
	return out, nil
}

// Service posts documents to the journal.
type Service struct {
	d          Deps
	orderCodes OrderVATCodes
}

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

// problem reports whether err is about the document or the chart --
// something the shop fixes -- rather than a failure worth retrying.
func problem(err error) (string, bool) {
	for _, p := range []error{posting.ErrExchangeRateMissing, posting.ErrAccountWithoutLedger, posting.ErrRoleMissing, posting.ErrNotADay,
		journal.ErrUnknownAccount} {
		if errors.Is(err, p) {
			code, _, _ := errs.CodeOf(err)
			return code, true
		}
	}
	return "", false
}

// Sync brings one document's postings in line with the document. It does
// nothing for a shop without a chart of accounts.
func (s *Service) Sync(ctx context.Context, t posting.SourceType, id string) error {
	if !t.Valid() {
		return posting.ErrUnknownSource
	}
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		acc, ok, err := s.accounts(ctx)
		if err != nil || !ok {
			return err
		}
		return s.sync(ctx, acc, t, id)
	})
	if code, ok := problem(err); ok {
		if rerr := s.record(ctx, t, id, code); rerr != nil {
			return fmt.Errorf("syncPosting: %w (and recording it: %v)", err, rerr)
		}
	}
	if err != nil {
		return fmt.Errorf("syncPosting %s: %w", t, err)
	}
	return nil
}

func (s *Service) record(ctx context.Context, t posting.SourceType, id, code string) error {
	return tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		p, err := s.d.Index.RecordProblem(ctx, t, id, code, s.d.Now().UTC())
		if err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.PostingFailed, id,
			eventrecord.Data{"source_type": string(t), "code": code, "attempts": p.Attempts})
	})
}

// accounts returns the role accounts; ok is false without a chart, or
// while the shop has not started bookkeeping on it (Setup.Held): nothing
// is posted or marked checked then, so the catch-up after it starts
// posts everything.
func (s *Service) accounts(ctx context.Context) (posting.Accounts, bool, error) {
	setup, err := s.d.Setups.Get(ctx)
	if err != nil || setup == nil || setup.Held {
		return posting.Accounts{}, false, err
	}
	chart, err := s.d.Chart.List(ctx)
	if err != nil {
		return posting.Accounts{}, false, err
	}
	acc, err := posting.AccountsFrom(chart)
	if err != nil {
		return acc, false, err
	}
	if acc.Revenue, err = s.revenueAccounts(ctx); err != nil {
		return posting.Accounts{}, false, err
	}
	return acc, true, nil
}

// revenueAccounts are the revenue accounts of the sales codes that have
// one, by code id.
func (s *Service) revenueAccounts(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	if s.d.VATCodes == nil {
		return out, nil
	}
	codes, err := s.d.VATCodes.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range codes {
		if c.RevenueAccountID != nil {
			out[c.ID] = *c.RevenueAccountID
		}
	}
	return out, nil
}

func (s *Service) sync(ctx context.Context, acc posting.Accounts, t posting.SourceType, id string) error {
	if err := s.d.Index.Lock(ctx, t, id); err != nil {
		return err
	}
	shop, err := s.d.Settings.Get(ctx)
	if err != nil {
		return err
	}
	// A document from before the books start is a record only: no entry,
	// and nothing about it can be a posting problem.
	before, err := s.d.Index.BeforeBooks(ctx, t, id)
	if err != nil {
		return err
	}
	var plan *posting.Plan
	if !before {
		if plan, err = s.plan(ctx, acc, shop.Currency(), string(shop.Language), t, id); err != nil {
			return err
		}
	}
	latest, err := s.d.Entries.LatestBySource(ctx, string(t), id)
	if err != nil {
		return err
	}
	lock, err := s.d.Poster.Lock(ctx)
	if err != nil {
		return err
	}
	a := posting.Decide(latest, plan, lock)
	if a.Reverse != "" {
		if _, err := s.d.Poster.Reverse(ctx, a.Reverse, a.ReverseOn); err != nil {
			return err
		}
	}
	if a.Post {
		// DocumentDate: an entry moved past the lock keeps the date it
		// belongs to, so the filed VAT period shows it as a correction.
		if _, err := s.d.Poster.Post(ctx, journal.Draft{Kind: journal.KindAuto, Date: a.PostOn, DocumentDate: plan.Date,
			Description: plan.Description, Source: &journal.Source{Type: string(t), ID: id, Version: a.Version}, Lines: plan.Lines}); err != nil {
			return err
		}
	}
	//events:delegated the journal poster records each posting and reversal
	if err := s.d.Index.MarkChecked(ctx, t, id); err != nil {
		return err
	}
	return s.d.Index.ClearProblem(ctx, t, id)
}

// plan reads the document and works out its entry; nil when it should
// have none (gone, a draft, paid from the bank).
func (s *Service) plan(ctx context.Context, acc posting.Accounts, currency, language string, t posting.SourceType, id string) (*posting.Plan, error) {
	switch t {
	case posting.SalesInvoice:
		inv, err := s.invoice(ctx, id)
		if err != nil || inv == nil || inv.Status != invoices.Issued || inv.IssueDate == nil {
			return nil, err
		}
		in := invoicePlan(inv)
		if in.RateMicros, err = s.invoiceRate(ctx, currency, inv); err != nil {
			return nil, err
		}
		return posting.ForInvoice(in, currency, acc)
	case posting.IncomingDocument:
		doc, err := s.document(ctx, id)
		if err != nil || doc == nil || doc.Status != incoming.Booked || !doc.Kind.Payable() || doc.DocumentDate == nil {
			return nil, err
		}
		self, err := s.selfAssessed(ctx)
		if err != nil {
			return nil, err
		}
		plan := documentPlan(doc, self)
		if plan.Receipt, err = s.receipt(ctx, doc, acc); err != nil {
			return nil, err
		}
		if plan.RateMicros, err = s.documentRate(ctx, currency, doc); err != nil {
			return nil, err
		}
		return posting.ForDocument(plan, currency, acc)
	case posting.InvoicePayment:
		inv, p, err := s.invoicePayment(ctx, id)
		if err != nil || p == nil || p.BankTransactionID != nil {
			return nil, err
		}
		pay := posting.Payment{PaidOn: p.PaidOn, Amount: p.AmountMinor, Currency: inv.Currency, Number: inv.Number, PartyID: inv.CustomerID,
			Account: deref(p.LedgerAccountID)}
		if pay.RateMicros, err = s.rateOn(ctx, currency, inv.Currency, p.PaidOn); err != nil {
			return nil, err
		}
		if pay.Settlement, err = s.invoiceSettlement(ctx, acc, currency, inv, p.ID); err != nil {
			return nil, err
		}
		return posting.ForInvoicePayment(pay, currency, acc)
	case posting.IncomingPayment:
		doc, p, err := s.incomingPayment(ctx, id)
		if err != nil || p == nil || p.BankTransactionID != nil {
			return nil, err
		}
		pay := posting.Payment{PaidOn: p.PaidOn, Amount: p.AmountMinor, Currency: doc.Currency, Number: doc.Reference, PartyID: doc.SupplierID,
			Account: deref(p.LedgerAccountID)}
		if pay.RateMicros, err = s.rateOn(ctx, currency, doc.Currency, p.PaidOn); err != nil {
			return nil, err
		}
		if pay.Settlement, err = s.documentSettlement(ctx, acc, currency, doc, p.ID); err != nil {
			return nil, err
		}
		return posting.ForIncomingPayment(pay, currency, acc)
	case posting.BankTransaction:
		tx, err := s.transaction(ctx, acc, currency, id)
		if err != nil || tx == nil {
			return nil, err
		}
		return posting.ForTransaction(*tx, currency, acc)
	case posting.StockDay:
		return s.stockDay(ctx, acc, language, id)
	case posting.FixedAsset, posting.AssetDepreciation, posting.AssetDisposal:
		return s.assetPlan(ctx, acc, language, t, id)
	}
	return nil, posting.ErrUnknownSource
}

// assetPlan plans a fixed asset's entries: the move off the purchase line
// once that is booked, each month written off, the disposal. None for an
// asset deleted, or a month not (or no longer) written off.
func (s *Service) assetPlan(ctx context.Context, acc posting.Accounts, language string, t posting.SourceType, id string) (*posting.Plan, error) {
	if s.d.Assets == nil {
		return nil, nil
	}
	assetID, month := id, time.Time{}
	if t == posting.AssetDepreciation {
		var ok bool
		var err error
		if assetID, month, ok, err = s.d.Assets.Month(ctx, id); err != nil || !ok {
			return nil, err
		}
	}
	a, err := s.d.Assets.Get(ctx, assetID)
	if errors.Is(err, assets.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch t {
	case posting.FixedAsset:
		if a.From == nil {
			return nil, nil
		}
		from, booked, err := s.d.Assets.LineAccount(ctx, *a.From)
		if err != nil || !booked {
			return nil, err
		}
		if from == "" {
			from = acc.Suspense
		}
		if from == a.AssetAccountID {
			// the line was booked on the asset account already
			return nil, nil
		}
		return posting.ForAssetPurchase(*a, from, language), nil
	case posting.AssetDepreciation:
		m, ok := a.MonthAt(month)
		if !ok || !a.Written(m, s.d.Now().UTC()) {
			return nil, nil
		}
		return posting.ForDepreciation(*a, m, language), nil
	}
	d, ok := a.Disposal()
	if !ok {
		return nil, nil
	}
	return posting.ForDisposal(*a, d, acc.DisposalResult, language)
}

// stockDay plans a day's stock entry: none before the shop keeps stock in
// the books, or once it stops.
func (s *Service) stockDay(ctx context.Context, acc posting.Accounts, language, id string) (*posting.Plan, error) {
	day, err := posting.DayFromID(id)
	if err != nil || s.d.Stock == nil {
		return nil, err
	}
	from, err := s.d.Stock.From(ctx)
	if err != nil || from == nil || day.Before(*from) {
		return nil, err
	}
	moves, err := s.d.Stock.Movements(ctx, day)
	if err != nil {
		return nil, err
	}
	return posting.ForStockDay(day, moves, acc.Stock, language)
}

// receipt is how a purchase invoice for goods received on a purchase
// order clears goods received; nil when the shop does not keep stock in
// the books, the invoice is from before it did, or nothing was received
// since. A credit note clears none: it books against its lines'
// categories.
func (s *Service) receipt(ctx context.Context, doc *incoming.Document, acc posting.Accounts) (*posting.Receipt, error) {
	if s.d.Stock == nil || doc.ReceivingRecordID == nil || doc.Kind.Sign() < 0 {
		return nil, nil
	}
	from, err := s.d.Stock.From(ctx)
	if err != nil || from == nil || doc.DocumentDate.Before(*from) {
		return nil, err
	}
	goods := map[string]bool{}
	for _, a := range []string{acc.Stock.Stock, acc.Stock.CostOfSales} {
		if a != "" {
			goods[a] = true
		}
	}
	if doc.DeliveryID != nil {
		value, received, first, err := s.d.Stock.DeliveryReceipt(ctx, *doc.DeliveryID, doc.ID, *from)
		if err != nil || !received {
			return nil, err
		}
		return posting.DeliveryReceipt(value, first, goods), nil
	}
	value, received, only, err := s.d.Stock.Receipt(ctx, *doc.ReceivingRecordID, *from)
	if err != nil || !received {
		return nil, err
	}
	return &posting.Receipt{Value: value, AtInvoice: !only, Goods: goods}, nil
}

func (s *Service) invoice(ctx context.Context, id string) (*invoices.Invoice, error) {
	inv, err := s.d.Invoices.Get(ctx, id)
	if errors.Is(err, invoices.ErrNotFound) {
		return nil, nil
	}
	return inv, err
}

func (s *Service) document(ctx context.Context, id string) (*incoming.Document, error) {
	doc, err := s.d.Documents.Get(ctx, id)
	if errors.Is(err, incoming.ErrNotFound) {
		return nil, nil
	}
	return doc, err
}

func (s *Service) invoicePayment(ctx context.Context, id string) (*invoices.Invoice, *invoices.Payment, error) {
	owner, err := s.d.Index.PaymentOwner(ctx, posting.InvoicePayment, id)
	if err != nil || owner == "" {
		return nil, nil, err
	}
	inv, err := s.invoice(ctx, owner)
	if err != nil || inv == nil {
		return nil, nil, err
	}
	for i := range inv.Payments {
		if inv.Payments[i].ID == id {
			return inv, &inv.Payments[i], nil
		}
	}
	return nil, nil, nil
}

func (s *Service) incomingPayment(ctx context.Context, id string) (*incoming.Document, *incoming.Payment, error) {
	owner, err := s.d.Index.PaymentOwner(ctx, posting.IncomingPayment, id)
	if err != nil || owner == "" {
		return nil, nil, err
	}
	doc, err := s.document(ctx, owner)
	if err != nil || doc == nil {
		return nil, nil, err
	}
	for i := range doc.Payments {
		if doc.Payments[i].ID == id {
			return doc, &doc.Payments[i], nil
		}
	}
	return nil, nil, nil
}

func (s *Service) transaction(ctx context.Context, acc posting.Accounts, shop, id string) (*posting.Transaction, error) {
	t, err := s.d.Bank.GetTransaction(ctx, id)
	if errors.Is(err, banking.ErrTransactionNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	account, err := s.d.Bank.GetAccount(ctx, t.AccountID)
	if err != nil {
		return nil, err
	}
	out := &posting.Transaction{BookingDate: t.BookingDate, Amount: t.AmountMinor, Description: t.CounterpartyName,
		Currency: account.Currency, LedgerAccountID: account.LedgerAccountID}
	if out.Description == "" {
		out.Description = t.Description
	}
	if len([]rune(out.Description)) > 500 {
		out.Description = string([]rune(out.Description)[:500])
	}
	if out.RateMicros, err = s.rateOn(ctx, shop, account.Currency, t.BookingDate); err != nil {
		return nil, err
	}
	pays, err := s.d.Matches.Payments(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, p := range pays {
		l := posting.Link{Amount: p.AmountMinor}
		switch p.Kind {
		case banking.TargetInvoice:
			l.Kind = posting.LinkInvoice
			inv, err := s.invoice(ctx, p.TargetID)
			if err != nil {
				return nil, err
			}
			if inv != nil {
				l.PartyID = inv.CustomerID
				if l.Settlement, err = s.invoiceSettlement(ctx, acc, shop, inv, p.PaymentID); err != nil {
					return nil, err
				}
			}
		case banking.TargetIncoming:
			l.Kind = posting.LinkIncoming
			doc, err := s.document(ctx, p.TargetID)
			if err != nil {
				return nil, err
			}
			if doc != nil {
				l.PartyID = doc.SupplierID
				if l.Settlement, err = s.documentSettlement(ctx, acc, shop, doc, p.PaymentID); err != nil {
					return nil, err
				}
			}
		default:
			return nil, posting.ErrUnknownSource
		}
		out.Links = append(out.Links, l)
	}
	allocs, err := s.d.Matches.Allocations(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, a := range allocs {
		switch {
		case a.LedgerAccountID != nil:
			out.Links = append(out.Links, posting.Link{Kind: posting.LinkCategory, Amount: a.AmountMinor, LedgerAccountID: *a.LedgerAccountID})
		case a.CounterAccountID != nil:
			other, err := s.d.Bank.GetAccount(ctx, *a.CounterAccountID)
			if err != nil {
				return nil, err
			}
			l := posting.Link{Kind: posting.LinkTransfer, Amount: a.AmountMinor}
			if other.LedgerAccountID != nil {
				l.LedgerAccountID = *other.LedgerAccountID
			}
			out.Links = append(out.Links, l)
		}
	}
	return out, nil
}

func invoicePlan(inv *invoices.Invoice) posting.Invoice {
	out := posting.Invoice{Number: inv.Number, IssueDate: *inv.IssueDate, Currency: inv.Currency,
		PricesIncludeTax: inv.PricesIncludeTax, CustomerID: inv.CustomerID}
	for _, l := range inv.Lines {
		line := posting.DocLine{Amount: inv.LineAmount(l), RateBasisPoints: l.VATRateBasisPoints,
			VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID}
		if l.Copied() {
			// Copied from an order: booked as charged there.
			net, vat := *l.NetMinor, *l.VATMinor
			line.Net, line.VAT = &net, &vat
		}
		out.Lines = append(out.Lines, line)
	}
	return out
}

// documentPlan is what a document books. Its lines count with the kind's
// sign: a credit note's, typed in positive, are booked negative, so its
// cost and purchase VAT are credited and the creditors debited.
func documentPlan(doc *incoming.Document, self map[string]bool) posting.Document {
	out := posting.Document{Reference: doc.Reference, Date: *doc.DocumentDate, Currency: doc.Currency,
		PricesIncludeTax: doc.PricesIncludeTax, SupplierID: doc.SupplierID}
	sign := doc.Kind.Sign()
	for _, l := range doc.Lines {
		out.Lines = append(out.Lines, posting.DocLine{Amount: sign * l.Amount(), RateBasisPoints: l.VATRateBasisPoints,
			VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID, SelfAssessed: l.VATCodeID != nil && self[*l.VATCodeID]})
	}
	return out
}

// SyncAll posts every document of the kinds given (all kinds when none):
// those that should be posted, and those posted before that no longer
// should be. changed narrows to documents that changed since they were
// last looked at (or never were, or have a problem) -- plus postings of
// documents that are gone. A problem with one document does not stop the
// others; it returns how many had one.
func (s *Service) SyncAll(ctx context.Context, changed bool, types ...posting.SourceType) (int, error) {
	if len(types) == 0 {
		types = posting.SourceTypes()
	}
	problems := 0
	for _, t := range types {
		ids, err := s.targets(ctx, t, changed)
		if err != nil {
			return problems, err
		}
		for _, id := range ids {
			if err := s.Sync(ctx, t, id); err != nil {
				if _, ok := problem(err); ok {
					problems++
					continue
				}
				return problems, err
			}
		}
	}
	return problems, nil
}

func (s *Service) targets(ctx context.Context, t posting.SourceType, changed bool) ([]string, error) {
	var out []string
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		setup, err := s.d.Setups.Get(ctx)
		if err != nil || setup == nil {
			return err
		}
		all, err := s.ids(ctx, t, false)
		if err != nil {
			return err
		}
		posted, err := s.d.Index.Posted(ctx, t)
		if err != nil {
			return err
		}
		want := all
		if changed {
			if want, err = s.d.Index.IDs(ctx, t, true); err != nil {
				return err
			}
		}
		seen := map[string]bool{}
		for _, id := range want {
			seen[id] = true
			out = append(out, id)
		}
		should := map[string]bool{}
		for _, id := range all {
			should[id] = true
		}
		for _, id := range posted {
			if !seen[id] && (!changed || !should[id]) {
				seen[id] = true
				out = append(out, id)
			}
		}
		return nil
	})
	return out, err
}

// ids are the documents of a kind that should be posted; a fixed asset's
// months are recorded as they come due.
func (s *Service) ids(ctx context.Context, t posting.SourceType, changed bool) ([]string, error) {
	if t != posting.AssetDepreciation {
		return s.d.Index.IDs(ctx, t, changed)
	}
	if s.d.Assets == nil {
		return nil, nil
	}
	return s.d.Assets.DueMonthIDs(ctx, tenant.IDFromContext(ctx), s.d.Now().UTC())
}

// RequestCatchUp asks for the documents changed since they were last
// looked at -- every document when full -- to be posted again, in the
// background (the event's consumer runs SyncAll).
func (s *Service) RequestCatchUp(ctx context.Context, full bool) error {
	return tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		setup, err := s.d.Setups.Get(ctx)
		if err != nil {
			return err
		}
		if setup == nil {
			return ledger.ErrNotSetUp
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.PostingCatchUpRequested, tenant.IDFromContext(ctx), eventrecord.Data{"full": full})
	})
}

// Status is what the Bookkeeping page shows about posting.
type Status struct {
	// Ledger is true once the chart of accounts is set up: documents post.
	Ledger   bool
	Problems int
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	var out Status
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		setup, err := s.d.Setups.Get(ctx)
		if err != nil {
			return err
		}
		out.Ledger = setup != nil
		list, err := s.d.Index.ListProblems(ctx)
		out.Problems = len(list)
		return err
	})
	return out, err
}

func (s *Service) Problems(ctx context.Context) ([]Problem, error) {
	var out []Problem
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		out, err = s.d.Index.ListProblems(ctx)
		return err
	})
	return out, err
}

// Retry posts a problem's document again; the problem is gone when it
// posts. It returns the problem as it stands after the try (nil when
// solved).
func (s *Service) Retry(ctx context.Context, problemID string) (*Problem, error) {
	var p *Problem
	if err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		p, err = s.d.Index.GetProblem(ctx, problemID)
		return err
	}); err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrProblemNotFound
	}
	if p.SourceType == posting.SalesOrder {
		if err := s.retryOrder(ctx, p); err != nil {
			return nil, err
		}
	} else if err := s.Sync(ctx, p.SourceType, p.SourceID); err != nil {
		if _, ok := problem(err); !ok {
			return nil, err
		}
	}
	var after *Problem
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		after, err = s.d.Index.GetProblem(ctx, problemID)
		return err
	})
	return after, err
}

// Runner is the daily catch-up job: every shop with a chart has the
// documents posted that changed since they were last looked at, and on
// Sundays every document looked at again -- the net for a change no
// timestamp shows, such as a match removed from a bank transaction.
type Runner struct{ s *Service }

func (s *Service) Runner() *Runner { return &Runner{s: s} }

func (r *Runner) Run(ctx context.Context) error {
	var ids []string
	if err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), r.s.d.DB, func(ctx context.Context) error {
		var err error
		ids, err = r.s.d.Index.Tenants(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("journalPosting: %w", err)
	}
	changed := r.s.d.Now().UTC().Weekday() != time.Sunday
	for _, id := range ids {
		if n, err := r.s.SyncAll(tenant.AsTenant(ctx, id), changed); err != nil {
			log.Printf("journal posting: tenant %s: %v", id, err)
		} else if n > 0 {
			log.Printf("journal posting: tenant %s: %d documents could not be posted", id, n)
		}
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
