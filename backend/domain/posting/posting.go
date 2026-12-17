// Package posting works out the journal entry each document of a shop
// should have: an issued sales invoice or credit note, a booked incoming
// document, a payment typed in by hand, or a bank transaction with what
// it is matched with. Posting follows the documents (accrual): turnover
// and costs on the document's date, money when it moves.
//
// A plan is compared with what was posted before; a document whose plan
// changed (reopened, matched again, deleted) has its old entry reversed
// and the new one posted as the next version.
package posting

import (
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
)

var (
	// ErrExchangeRateMissing: the document or bank account is in another
	// currency than the shop's and there is no exchange rate to turn it
	// into the shop's currency.
	ErrExchangeRateMissing = errs.New("POSTING_EXCHANGE_RATE_MISSING", "the document is in another currency and has no exchange rate")
	// ErrAccountWithoutLedger: a financial account has no ledger account to
	// post its transactions to.
	ErrAccountWithoutLedger = errs.New("POSTING_ACCOUNT_WITHOUT_LEDGER", "the financial account has no ledger account")
	// ErrRoleMissing: the chart has no account for a role the posting
	// needs.
	ErrRoleMissing = errs.New("POSTING_ROLE_ACCOUNT_MISSING", "the chart of accounts lacks an account the books need")
	// ErrUnknownSource: not a kind of document that posts.
	ErrUnknownSource = errs.New("POSTING_UNKNOWN_SOURCE", "unknown kind of document")
)

// SourceType is a kind of document that posts.
type SourceType string

const (
	SalesInvoice     SourceType = "sales_invoice"
	IncomingDocument SourceType = "incoming_document"
	InvoicePayment   SourceType = "invoice_payment"
	IncomingPayment  SourceType = "incoming_payment"
	BankTransaction  SourceType = "bank_transaction"
	// SalesOrder is a problem-only source: an order does not post, but one
	// with a line that got no VAT code (vat.ErrNoCodeForSalesLine) is
	// listed among the posting problems, where trying it again gives its
	// lines their codes. Not among SourceTypes: nothing catches it up.
	SalesOrder SourceType = "sales_order"
)

// SourceTypes are every kind of document that posts, in the order a
// catch-up posts them.
func SourceTypes() []SourceType {
	return []SourceType{SalesInvoice, IncomingDocument, InvoicePayment, IncomingPayment, BankTransaction, StockDay,
		FixedAsset, AssetDepreciation, AssetDisposal}
}

func (t SourceType) Valid() bool {
	for _, x := range SourceTypes() {
		if x == t {
			return true
		}
	}
	return false
}

// Accounts are the ledger accounts of the roles postings use.
type Accounts struct {
	Debtors, Creditors, VATPayable, InputVAT, Sales, Suspense string
	// Stock are the stock roles' accounts; only needed once the shop keeps
	// stock in the books.
	Stock StockAccounts
	// DisposalResult takes the gain or loss on disposing of a fixed asset;
	// "" until the shop sets up its fixed asset accounts.
	DisposalResult string
	// ExchangeResult takes the gain or loss when a document in another
	// currency is paid at another rate than it was booked at; "" when the
	// chart has no account for it yet.
	ExchangeResult string
	// Revenue is the revenue account of each sales VAT code that has one
	// (by code id): a sales line without a category books its turnover
	// there, else on Sales.
	Revenue map[string]string
}

// revenue is the account a sales line without a category books on.
func (acc Accounts) revenue(l DocLine) string {
	if l.VATCodeID != nil {
		if id := acc.Revenue[*l.VATCodeID]; id != "" {
			return id
		}
	}
	return acc.Sales
}

// AccountsFrom picks the role accounts out of a chart.
func AccountsFrom(chart []ledger.Account) (Accounts, error) {
	by := map[ledger.Role]string{}
	for _, a := range chart {
		if a.Role != "" {
			by[a.Role] = a.ID
		}
	}
	acc := Accounts{
		Debtors: by[ledger.RoleDebtors], Creditors: by[ledger.RoleCreditors], VATPayable: by[ledger.RoleVATPayable],
		InputVAT: by[ledger.RoleInputVAT], Sales: by[ledger.RoleSales], Suspense: by[ledger.RoleSuspense],
		Stock: StockAccountsFrom(chart), DisposalResult: by[ledger.RoleDisposalResult],
		ExchangeResult: by[ledger.RoleExchangeResult],
	}
	for _, id := range []string{acc.Debtors, acc.Creditors, acc.VATPayable, acc.InputVAT, acc.Sales, acc.Suspense} {
		if id == "" {
			return Accounts{}, ErrRoleMissing
		}
	}
	return acc, nil
}

// Plan is the entry a document should have.
type Plan struct {
	Date        time.Time
	Description string
	Lines       []journal.Line
}

func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// finish drops zero lines and numbers the rest; nil when nothing is left.
func finish(date time.Time, description string, lines []journal.Line) *Plan {
	out := make([]journal.Line, 0, len(lines))
	for _, l := range lines {
		if l.AmountMinor != 0 {
			l.Position = len(out)
			out = append(out, l)
		}
	}
	if len(out) < 2 {
		return nil
	}
	return &Plan{Date: day(date), Description: strings.TrimSpace(description), Lines: out}
}

func sameCurrency(doc, shop string) bool { return strings.EqualFold(doc, shop) }

// DocLine is a line of a sales invoice or incoming document as posting
// sees it.
type DocLine struct {
	// Amount is the line total, VAT included when the document's prices
	// include it.
	Amount          int64
	RateBasisPoints int
	VATCodeID       *string
	// LedgerAccountID is the line's category; nil books it on the
	// document's default account.
	LedgerAccountID *string
	// SelfAssessed: the supplier charged no VAT and the shop owes it
	// itself (reverse charge, EU purchases, imports); Amount is the net
	// cost and the VAT is owed and reclaimed at once.
	SelfAssessed bool
	// Net and VAT are set (both) on a sales invoice line copied from an
	// order: what it charged, booked as is. Amount is then only how the
	// line shows; nil on a line typed in, whose VAT is worked out.
	Net, VAT *int64
}

func (l DocLine) charged() bool { return l.Net != nil && l.VAT != nil }

type group struct {
	rate    int
	account string
	vatCode *string
	amount  int64
	net     int64
	vat     int64
	// fixedNet and fixedVAT are the charged lines' (DocLine.Net), added
	// to net and vat as they are.
	fixedNet, fixedVAT int64
}

func key(rate int, account string, code *string) string {
	c := ""
	if code != nil {
		c = *code
	}
	return strings.Join([]string{strconv.Itoa(rate), account, c}, "\x00")
}

// spread works out each group's net and VAT the way a document adds up
// (a line without a category on the account fallback gives it):
// lines summed per rate, VAT rounded once per rate (half away from
// zero), and that VAT shared over the rate's groups by amount. Lines
// with the amounts they charged (DocLine.Net) add those as they are.
func spread(lines []DocLine, pricesIncludeTax bool, fallback func(DocLine) string) []group {
	var gs []*group
	at := map[string]*group{}
	for _, l := range lines {
		acc := fallback(l)
		if l.LedgerAccountID != nil && *l.LedgerAccountID != "" {
			acc = *l.LedgerAccountID
		}
		k := key(l.RateBasisPoints, acc, l.VATCodeID)
		g, ok := at[k]
		if !ok {
			g = &group{rate: l.RateBasisPoints, account: acc, vatCode: l.VATCodeID}
			at[k] = g
			gs = append(gs, g)
		}
		if l.charged() {
			g.fixedNet += *l.Net
			g.fixedVAT += *l.VAT
			continue
		}
		g.amount += l.Amount
	}
	byRate := map[int][]*group{}
	var rates []int
	for _, g := range gs {
		if _, ok := byRate[g.rate]; !ok {
			rates = append(rates, g.rate)
		}
		byRate[g.rate] = append(byRate[g.rate], g)
	}
	for _, rate := range rates {
		members := byRate[rate]
		var sum int64
		weights := make([]int64, len(members))
		for i, g := range members {
			sum += g.amount
			weights[i] = g.amount
		}
		var vat int64
		if pricesIncludeTax {
			vat = roundDiv(sum*int64(rate), int64(10000+rate))
		} else {
			vat = roundDiv(sum*int64(rate), 10000)
		}
		for i, share := range split(vat, weights) {
			g := members[i]
			g.vat = share
			if pricesIncludeTax {
				g.net = g.amount - share
			} else {
				g.net = g.amount
			}
		}
	}
	out := make([]group, len(gs))
	for i, g := range gs {
		g.net += g.fixedNet
		g.vat += g.fixedVAT
		out[i] = *g
	}
	return out
}

// split shares total over weights in proportion, the rounding left over
// going to the heaviest weight.
func split(total int64, weights []int64) []int64 {
	out := make([]int64, len(weights))
	if len(weights) == 0 || total == 0 {
		return out
	}
	heaviest := 0
	var sum int64
	for i, w := range weights {
		sum += w
		if abs(w) > abs(weights[heaviest]) {
			heaviest = i
		}
	}
	if sum == 0 {
		out[heaviest] = total
		return out
	}
	var given int64
	for i, w := range weights {
		share := new(big.Int).Mul(big.NewInt(total), big.NewInt(w))
		share.Quo(share, big.NewInt(sum))
		out[i] = share.Int64()
		given += out[i]
	}
	out[heaviest] += total - given
	return out
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// roundDiv divides, rounding half away from zero.
func roundDiv(n, d int64) int64 {
	if (n < 0) != (d < 0) {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

// vatLines adds the VAT of the groups up per VAT code, in the order the
// codes first appear, on account; sign turns them to the entry's side.
func vatLines(gs []group, account string, sign int64) []journal.Line {
	var out []journal.Line
	at := map[string]int{}
	for _, g := range gs {
		k := ""
		if g.vatCode != nil {
			k = *g.vatCode
		}
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, journal.Line{AccountID: account, VATCodeID: g.vatCode})
		}
		out[i].AmountMinor += sign * g.vat
	}
	return out
}

// Invoice is an issued sales invoice or credit note (a credit note's
// amounts are negative).
type Invoice struct {
	Number    string
	IssueDate time.Time
	Currency  string
	// RateMicros is the exchange rate frozen on the invoice (1 unit of the
	// shop's currency in millionths of Currency); only read when Currency
	// is not the shop's.
	RateMicros       int64
	PricesIncludeTax bool
	CustomerID       *string
	Lines            []DocLine
}

// ForInvoice: debtors are owed the gross; each category takes its net
// turnover and each VAT code its VAT owed. Lines without a category go to
// their VAT code's revenue account, or to sales.
func ForInvoice(inv Invoice, shopCurrency string, acc Accounts) (*Plan, error) {
	foreign := !sameCurrency(inv.Currency, shopCurrency)
	if foreign && inv.RateMicros <= 0 {
		return nil, ErrExchangeRateMissing
	}
	gs := spread(inv.Lines, inv.PricesIncludeTax, acc.revenue)
	var gross int64
	lines := []journal.Line{{AccountID: acc.Debtors, CustomerID: inv.CustomerID}}
	for _, g := range gs {
		gross += g.net + g.vat
		lines = append(lines, journal.Line{AccountID: g.account, AmountMinor: -g.net, VATCodeID: g.vatCode})
	}
	lines[0].AmountMinor = gross
	lines = append(lines, vatLines(gs, acc.VATPayable, -1)...)
	if foreign {
		lines = convertLines(lines, 0, strings.ToUpper(inv.Currency), inv.RateMicros)
	}
	return finish(inv.IssueDate, inv.Number, lines), nil
}

// Document is a booked purchase invoice or receipt.
type Document struct {
	Reference string
	Date      time.Time
	Currency  string
	// RateMicros is the exchange rate frozen on the document, as on
	// Invoice.
	RateMicros       int64
	PricesIncludeTax bool
	SupplierID       *string
	Lines            []DocLine
	// Receipt is set when the document invoices goods received on a
	// purchase order and the shop keeps stock in the books.
	Receipt *Receipt
}

// ForDocument: each category takes its net cost and each VAT code its
// VAT to reclaim; creditors are owed the gross. Lines without a category
// wait on the suspense account until sorted out.
func ForDocument(doc Document, shopCurrency string, acc Accounts) (*Plan, error) {
	foreign := !sameCurrency(doc.Currency, shopCurrency)
	if foreign && doc.RateMicros <= 0 {
		return nil, ErrExchangeRateMissing
	}
	var charged, self []DocLine
	for _, l := range doc.Lines {
		if l.SelfAssessed {
			self = append(self, l)
		} else {
			charged = append(charged, l)
		}
	}
	var lines []journal.Line
	var gross int64
	suspense := func(DocLine) string { return acc.Suspense }
	gs := spread(charged, doc.PricesIncludeTax, suspense)
	for _, g := range gs {
		gross += g.net + g.vat
		lines = append(lines, journal.Line{AccountID: g.account, AmountMinor: g.net, VATCodeID: g.vatCode})
	}
	lines = append(lines, vatLines(gs, acc.InputVAT, 1)...)
	if len(self) > 0 {
		ss := spread(self, false, suspense)
		for _, g := range ss {
			gross += g.net
			lines = append(lines, journal.Line{AccountID: g.account, AmountMinor: g.net, VATCodeID: g.vatCode})
		}
		lines = append(lines, vatLines(ss, acc.InputVAT, 1)...)
		lines = append(lines, vatLines(ss, acc.VATPayable, -1)...)
	}
	if doc.Receipt != nil {
		var err error
		if lines, err = clearReceipt(lines, doc.Receipt, acc.Suspense, acc.Stock); err != nil {
			return nil, err
		}
	}
	lines = append(lines, journal.Line{AccountID: acc.Creditors, AmountMinor: -gross, SupplierID: doc.SupplierID})
	if foreign {
		lines = convertLines(lines, len(lines)-1, strings.ToUpper(doc.Currency), doc.RateMicros)
	}
	return finish(doc.Date, doc.Reference, lines), nil
}

// Payment is a payment typed in by hand on a sales invoice (money in) or
// an incoming document (money out). Amount is positive for a payment,
// negative for a refund.
type Payment struct {
	PaidOn   time.Time
	Amount   int64
	Currency string
	// Number is the invoice's number or the document's reference.
	Number string
	// PartyID is the invoice's customer or the document's supplier.
	PartyID *string
	// RateMicros is the exchange rate on PaidOn and Settlement how the
	// document is cleared; only read when Currency is not the shop's.
	RateMicros int64
	Settlement *Settlement
	// Account is where a payment that did not pass the bank was booked
	// (a loan, a write-off); "" waits on the suspense account.
	Account string
}

// money is the account the payment's money is on.
func (p Payment) money(acc Accounts) string {
	if p.Account != "" {
		return p.Account
	}
	return acc.Suspense
}

// ForInvoicePayment: the money is somewhere -- the suspense account holds
// it until the bank transaction it came in with is posted, or the account
// it was booked on -- and the debtors are owed that much less.
func ForInvoicePayment(p Payment, shopCurrency string, acc Accounts) (*Plan, error) {
	if !sameCurrency(p.Currency, shopCurrency) {
		return foreignPayment(p, acc, acc.Debtors, -1)
	}
	return finish(p.PaidOn, p.Number, []journal.Line{
		{AccountID: p.money(acc), AmountMinor: p.Amount},
		{AccountID: acc.Debtors, AmountMinor: -p.Amount, CustomerID: p.PartyID},
	}), nil
}

// ForIncomingPayment: the creditors are owed that much less; the money
// left from the suspense account until the bank transaction is posted.
func ForIncomingPayment(p Payment, shopCurrency string, acc Accounts) (*Plan, error) {
	if !sameCurrency(p.Currency, shopCurrency) {
		return foreignPayment(p, acc, acc.Creditors, 1)
	}
	return finish(p.PaidOn, p.Number, []journal.Line{
		{AccountID: acc.Creditors, AmountMinor: p.Amount, SupplierID: p.PartyID},
		{AccountID: p.money(acc), AmountMinor: -p.Amount},
	}), nil
}

// LinkKind is what part of a bank transaction is matched with.
type LinkKind string

const (
	LinkInvoice  LinkKind = "invoice"
	LinkIncoming LinkKind = "incoming"
	LinkCategory LinkKind = "category"
	LinkTransfer LinkKind = "transfer"
)

// Link is a match of a bank transaction. Amount has the transaction's
// sign.
type Link struct {
	Kind   LinkKind
	Amount int64
	// LedgerAccountID is the category of a LinkCategory, or the other
	// financial account's own ledger account of a LinkTransfer ("" when
	// that account has none).
	LedgerAccountID string
	// PartyID is the customer of a LinkInvoice or the supplier of a
	// LinkIncoming.
	PartyID *string
	// Settlement is how a LinkInvoice or LinkIncoming clears a document
	// in another currency than the shop's; nil otherwise.
	Settlement *Settlement
}

// Transaction is a bank transaction with its account and matches.
type Transaction struct {
	BookingDate time.Time
	Amount      int64
	Description string
	Currency    string
	// LedgerAccountID is the financial account's own ledger account.
	LedgerAccountID *string
	Links           []Link
	// RateMicros is the exchange rate on BookingDate; only read when
	// Currency is not the shop's.
	RateMicros int64
}

// ForTransaction: the account's ledger account moves by the amount; each
// match books its part (debtors for a sales invoice, creditors for an
// incoming document, a category, or another of the shop's financial
// accounts the money moved from or to -- recorded on this side only, as
// banking keeps it); what is not matched waits on the suspense account.
func ForTransaction(t Transaction, shopCurrency string, acc Accounts) (*Plan, error) {
	if !sameCurrency(t.Currency, shopCurrency) {
		return foreignTransaction(t, acc)
	}
	if t.LedgerAccountID == nil || *t.LedgerAccountID == "" {
		return nil, ErrAccountWithoutLedger
	}
	lines := []journal.Line{{AccountID: *t.LedgerAccountID, AmountMinor: t.Amount}}
	rest := t.Amount
	for _, l := range t.Links {
		line := journal.Line{AmountMinor: -l.Amount}
		switch l.Kind {
		case LinkInvoice:
			line.AccountID, line.CustomerID = acc.Debtors, l.PartyID
		case LinkIncoming:
			line.AccountID, line.SupplierID = acc.Creditors, l.PartyID
		case LinkCategory:
			line.AccountID = l.LedgerAccountID
		case LinkTransfer:
			if l.LedgerAccountID == "" {
				return nil, ErrAccountWithoutLedger
			}
			line.AccountID = l.LedgerAccountID
		default:
			return nil, ErrUnknownSource
		}
		rest -= l.Amount
		lines = append(lines, line)
	}
	lines = append(lines, journal.Line{AccountID: acc.Suspense, AmountMinor: -rest})
	return finish(t.BookingDate, t.Description, lines), nil
}

// Action is what to do to bring a document's postings in line with its
// plan.
type Action struct {
	// Reverse is the entry to reverse, or "".
	Reverse string
	// ReverseOn is the reversal's date: the reversed entry's own, or the
	// first open day when that is locked.
	ReverseOn time.Time
	// Post is true when the plan is to be posted as Version on PostOn:
	// the document's date, or the first open day when that is locked.
	Post    bool
	Version int
	PostOn  time.Time
}

// sameDate: posted on the planned date, or -- the planned date being
// locked -- moved after it to an open day.
func sameDate(posted, planned time.Time, lock periods.Lock) bool {
	return posted.Equal(planned) || lock.Locked(planned) && posted.After(planned)
}

// None reports whether nothing needs doing.
func (a Action) None() bool { return a.Reverse == "" && !a.Post }

// Decide compares a document's latest posting with its plan (nil: the
// document should have no entry, such as one deleted or reopened). A
// change to a document in a locked period is corrected in the first open
// one; an entry already moved there for a locked document date counts as
// posted on that date.
func Decide(latest *journal.Entry, plan *Plan, lock periods.Lock) Action {
	var current *journal.Entry
	version := 1
	if latest != nil {
		if latest.Source != nil {
			version = latest.Source.Version + 1
		}
		if latest.ReversedByID == "" {
			current = latest
		}
	}
	if current != nil && plan != nil && sameDate(current.Date, plan.Date, lock) && current.Description == plan.Description &&
		journal.SameLines(current.Lines, plan.Lines) {
		return Action{}
	}
	var a Action
	if current != nil {
		a.Reverse, a.ReverseOn = current.ID, lock.Open(current.Date)
	}
	if plan != nil {
		a.Post, a.Version, a.PostOn = true, version, lock.Open(plan.Date)
	}
	return a
}
