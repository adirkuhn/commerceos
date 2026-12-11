// Package journal holds a shop's books: journal entries, each a set of
// lines on ledger accounts whose debits and credits are equal. Entries
// are never changed or deleted once posted; a mistake is corrected by a
// reversal, an entry with every line negated.
package journal

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotFound            = errs.New("JOURNAL_ENTRY_NOT_FOUND", "journal entry not found")
	ErrUnbalanced          = errs.New("UNBALANCED_ENTRY", "the debits and credits of an entry must be equal")
	ErrTooFewLines         = errs.New("JOURNAL_ENTRY_TOO_FEW_LINES", "an entry needs at least two lines")
	ErrZeroLine            = errs.New("JOURNAL_LINE_ZERO", "every line of an entry needs an amount")
	ErrBothSides           = errs.New("JOURNAL_LINE_BOTH_SIDES", "a line is either a debit or a credit, not both")
	ErrAccountRequired     = errs.New("JOURNAL_LINE_ACCOUNT_REQUIRED", "every line of an entry needs a ledger account")
	ErrUnknownAccount      = errs.New("JOURNAL_LINE_UNKNOWN_ACCOUNT", "a line's ledger account is not in the shop's chart of accounts")
	ErrDateRequired        = errs.New("JOURNAL_ENTRY_DATE_REQUIRED", "an entry needs a date")
	ErrInvalidKind         = errs.New("JOURNAL_ENTRY_INVALID_KIND", "unknown kind of journal entry")
	ErrInvalidSource       = errs.New("JOURNAL_ENTRY_INVALID_SOURCE", "an automatic entry names the document it comes from; other entries do not")
	ErrAlreadyReversed     = errs.New("JOURNAL_ENTRY_ALREADY_REVERSED", "this entry is already reversed")
	ErrReverseReversal     = errs.New("JOURNAL_ENTRY_IS_REVERSAL", "a reversal cannot be reversed; post the entry again instead")
	ErrReversalBeforeEntry = errs.New("JOURNAL_REVERSAL_BEFORE_ENTRY", "a reversal cannot be dated before the entry it reverses")
	// ErrPartyAccount: a customer owes the shop (its debtors account), a
	// supplier is owed (its creditors account).
	ErrPartyAccount  = errs.New("JOURNAL_LINE_PARTY_ACCOUNT", "a customer goes on the debtors account, a supplier on the creditors account")
	ErrUnknownParty  = errs.New("JOURNAL_LINE_UNKNOWN_PARTY", "a line's customer or supplier does not exist")
	ErrTwoParties    = errs.New("JOURNAL_LINE_TWO_PARTIES", "a line names a customer or a supplier, not both")
	ErrNotReversible = errs.New("JOURNAL_ENTRY_NOT_REVERSIBLE", "only entries made by hand can be reversed here; automatic entries follow their document")
	// ErrDocumentDateAfterEntry: a document date is kept only on an entry
	// posted from a document and moved past the lock, so after it.
	ErrDocumentDateAfterEntry = errs.New("JOURNAL_ENTRY_DOCUMENT_DATE", "a document date is only kept on an automatic entry booked after it")
	// ErrAppendOnly: the database refused to change or delete a posted
	// entry.
	ErrAppendOnly = errs.New("JOURNAL_APPEND_ONLY", "posted journal entries cannot be changed or deleted")
)

// Kind says where an entry comes from.
type Kind string

const (
	// KindManual is typed in by hand.
	KindManual Kind = "manual"
	// KindOpening holds the balances the books start from.
	KindOpening Kind = "opening"
	// KindAuto is posted from a document, such as an invoice.
	KindAuto Kind = "auto"
	// KindReversal cancels another entry.
	KindReversal Kind = "reversal"
	// KindClosing closes a financial year: it moves the year's result
	// from the profit-and-loss accounts to the result account.
	KindClosing Kind = "closing"
)

func (k Kind) Valid() bool {
	switch k {
	case KindManual, KindOpening, KindAuto, KindReversal, KindClosing:
		return true
	}
	return false
}

// Source names the document an automatic entry is posted from. Version
// counts the postings of that document: posting it again after a
// reversal takes the next version, so posting is idempotent per version.
type Source struct {
	Type    string
	ID      string
	Version int
	// ParentID is what the document belongs to, for finding it: the
	// invoice or incoming document of a payment, the financial account of
	// a bank transaction; read, not stored.
	ParentID string
}

var sourceType = regexp.MustCompile(`^[a-z][a-z_]*[a-z]$`)

func (s Source) valid() bool {
	return sourceType.MatchString(s.Type) && s.ID != "" && s.Version >= 1
}

// Line is one amount on a ledger account: positive is a debit, negative
// a credit. A line posted from a document may name the VAT code it falls
// under (on the turnover or cost it is charged on and on the VAT itself)
// and the customer or supplier it is owed by or to.
type Line struct {
	ID          string
	Position    int
	AccountID   string
	AmountMinor int64
	Description string
	VATCodeID   *string
	CustomerID  *string
	SupplierID  *string
	// PartyName is the name of that customer or supplier now, "" without
	// one or when it was deleted; read, not stored.
	PartyName string
	// ForeignCurrency and ForeignAmountMinor are the amount in the
	// document's or bank account's own currency when that is not the
	// shop's; "" and 0 otherwise. AmountMinor is always in the shop's
	// currency.
	ForeignCurrency    string
	ForeignAmountMinor int64
}

func sameRef(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// SameLines reports whether two sets of lines book the same, line for
// line: account, amount, text, VAT code, party and foreign amount.
func SameLines(a, b []Line) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.AccountID != y.AccountID || x.AmountMinor != y.AmountMinor || x.Description != y.Description ||
			!sameRef(x.VATCodeID, y.VATCodeID) || !sameRef(x.CustomerID, y.CustomerID) || !sameRef(x.SupplierID, y.SupplierID) ||
			x.ForeignCurrency != y.ForeignCurrency || x.ForeignAmountMinor != y.ForeignAmountMinor {
			return false
		}
	}
	return true
}

// LineFromSides makes a line from a debit or a credit, as typed in.
func LineFromSides(accountID string, debit, credit int64, description string) (Line, error) {
	switch {
	case debit < 0 || credit < 0:
		return Line{}, ErrZeroLine
	case debit > 0 && credit > 0:
		return Line{}, ErrBothSides
	}
	return Line{AccountID: accountID, AmountMinor: debit - credit, Description: description}, nil
}

func (l Line) Debit() int64 {
	if l.AmountMinor > 0 {
		return l.AmountMinor
	}
	return 0
}

func (l Line) Credit() int64 {
	if l.AmountMinor < 0 {
		return -l.AmountMinor
	}
	return 0
}

// Entry is a posted journal entry. Amounts are in the shop's currency.
type Entry struct {
	ID          string
	TenantID    string
	Kind        Kind
	Date        time.Time
	Description string
	Source      *Source
	// DocumentDate is the date of the document an automatic entry is
	// posted from, kept when the entry is booked later because that date
	// was locked (zero otherwise): the period the entry belongs to.
	DocumentDate time.Time
	// ReversesID is the entry a reversal cancels.
	ReversesID string
	CreatedAt  time.Time
	Lines      []Line

	// ReversedByID is the reversal of this entry, if any; read, not stored.
	ReversedByID string
	// CorrectsVATPeriod is the filed VAT period an entry moved past the
	// lock belongs to, if any: the entry corrects that return. Read, not
	// stored.
	CorrectsVATPeriod *PeriodRef
}

// PeriodRef names a VAT period.
type PeriodRef struct {
	ID         string
	Start, End time.Time
}

// Total is what the entry's debits (and so its credits) come to.
func (e Entry) Total() int64 {
	var sum int64
	for _, l := range e.Lines {
		sum += l.Debit()
	}
	return sum
}

// Draft is an entry to post.
type Draft struct {
	Kind        Kind
	Date        time.Time
	Description string
	Source      *Source
	// DocumentDate is the document's own date when Date is later, the
	// document's date being locked; zero when they are the same.
	DocumentDate time.Time
	Lines        []Line
}

// day keeps the calendar day of t, as the poster meant it.
func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// NewEntry checks a draft and makes the entry to post. Reversals are made
// with Entry.Reverse only.
func NewEntry(tenantID string, d Draft, now time.Time) (*Entry, error) {
	if !d.Kind.Valid() || d.Kind == KindReversal {
		return nil, ErrInvalidKind
	}
	if (d.Kind == KindAuto) != (d.Source != nil) || (d.Source != nil && !d.Source.valid()) {
		return nil, ErrInvalidSource
	}
	if d.Date.IsZero() {
		return nil, ErrDateRequired
	}
	ls, err := checkLines(d.Lines)
	if err != nil {
		return nil, err
	}
	e := &Entry{TenantID: tenantID, Kind: d.Kind, Date: day(d.Date), Description: strings.TrimSpace(d.Description),
		CreatedAt: now, Lines: ls}
	if !d.DocumentDate.IsZero() && !day(d.DocumentDate).Equal(e.Date) {
		if d.Kind != KindAuto || day(d.DocumentDate).After(e.Date) {
			return nil, ErrDocumentDateAfterEntry
		}
		e.DocumentDate = day(d.DocumentDate)
	}
	if d.Source != nil {
		src := *d.Source
		e.Source = &src
	}
	return e, nil
}

func checkLines(in []Line) ([]Line, error) {
	if len(in) < 2 {
		return nil, ErrTooFewLines
	}
	out := make([]Line, len(in))
	var sum int64
	for i, l := range in {
		if l.AccountID == "" {
			return nil, ErrAccountRequired
		}
		if l.AmountMinor == 0 {
			return nil, ErrZeroLine
		}
		if l.CustomerID != nil && l.SupplierID != nil {
			return nil, ErrTwoParties
		}
		sum += l.AmountMinor
		out[i] = Line{Position: i, AccountID: l.AccountID, AmountMinor: l.AmountMinor, Description: strings.TrimSpace(l.Description),
			VATCodeID: l.VATCodeID, CustomerID: l.CustomerID, SupplierID: l.SupplierID,
			ForeignCurrency: l.ForeignCurrency, ForeignAmountMinor: l.ForeignAmountMinor}
		if l.ForeignCurrency == "" {
			out[i].ForeignAmountMinor = 0
		}
	}
	if sum != 0 {
		return nil, ErrUnbalanced
	}
	return out, nil
}

// Reverse makes the entry that cancels e on date: every line negated.
func (e *Entry) Reverse(date time.Time, now time.Time) (*Entry, error) {
	if e.Kind == KindReversal {
		return nil, ErrReverseReversal
	}
	if e.ReversedByID != "" {
		return nil, ErrAlreadyReversed
	}
	if date.IsZero() {
		return nil, ErrDateRequired
	}
	d := day(date)
	if d.Before(e.Date) {
		return nil, ErrReversalBeforeEntry
	}
	r := &Entry{TenantID: e.TenantID, Kind: KindReversal, Date: d, ReversesID: e.ID, CreatedAt: now,
		Lines: make([]Line, len(e.Lines))}
	for i, l := range e.Lines {
		r.Lines[i] = Line{Position: i, AccountID: l.AccountID, AmountMinor: -l.AmountMinor, Description: l.Description,
			VATCodeID: l.VATCodeID, CustomerID: l.CustomerID, SupplierID: l.SupplierID,
			ForeignCurrency: l.ForeignCurrency, ForeignAmountMinor: -l.ForeignAmountMinor}
	}
	return r, nil
}

// Filter narrows the journal.
type Filter struct {
	From, To  *time.Time
	AccountID string
	Kind      Kind
	// Text matches the entry's or a line's description.
	Text string
	// SourceType and SourceID narrow to the entries posted from one
	// document, and their reversals.
	SourceType, SourceID string
	Page, PerPage        int
}

// LedgerLine is one line on an account, with the account's balance after
// it.
type LedgerLine struct {
	EntryID          string
	EntryKind        Kind
	EntryDate        time.Time
	EntryDescription string
	Description      string
	AmountMinor      int64
	BalanceMinor     int64
}

// AccountQuery asks for one account's lines between From and To (either
// may be nil), oldest first.
type AccountQuery struct {
	AccountID     string
	From, To      *time.Time
	Page, PerPage int
	// YearStart, set for a profit-and-loss account, leaves the lines
	// before it out of the opening balance: such accounts start each
	// financial year at zero.
	YearStart *time.Time
}

// AccountLedger is a page of an account's lines. OpeningMinor is the
// balance before From; ClosingMinor the balance at To.
type AccountLedger struct {
	OpeningMinor int64
	ClosingMinor int64
	DebitMinor   int64
	CreditMinor  int64
	Lines        []LedgerLine
	Total        int
}

// Span is a period of days, From through To.
type Span struct{ From, To time.Time }

// Balance is one account's line in a trial balance.
type Balance struct {
	AccountID    string
	Code         string
	Name         string
	Type         string
	OpeningMinor int64
	DebitMinor   int64
	CreditMinor  int64
}

// ClosingMinor is the account's balance at the end of the period.
func (b Balance) ClosingMinor() int64 { return b.OpeningMinor + b.DebitMinor - b.CreditMinor }

// Store posts entries and reads them back, scoped to the tenant in ctx
// by RLS.
type Store interface {
	// Insert stores a new entry and its lines and sets their ids.
	Insert(ctx context.Context, e *Entry) error
	// Get returns ErrNotFound when there is no such entry.
	Get(ctx context.Context, id string) (*Entry, error)
	// FindBySource returns nil when nothing was posted for src yet.
	FindBySource(ctx context.Context, src Source) (*Entry, error)
	// LatestBySource returns the entry of the document's highest version
	// (with its reversal, if any), or nil when it was never posted.
	LatestBySource(ctx context.Context, sourceType, sourceID string) (*Entry, error)
	// CurrentOpening returns the opening entry not reversed, or nil.
	CurrentOpening(ctx context.Context) (*Entry, error)
	// LockOpening holds the shop's opening balance until the transaction
	// ends, so two changes to it cannot both post one.
	LockOpening(ctx context.Context) error
}

// Reader answers the journal's reports.
type Reader interface {
	List(ctx context.Context, f Filter) ([]Entry, int, error)
	AccountLines(ctx context.Context, q AccountQuery) (AccountLedger, error)
	// TrialBalance lists every account with a balance or movement. With
	// yearStart, the profit-and-loss accounts' lines before it count on
	// the result account instead.
	TrialBalance(ctx context.Context, from, to, yearStart *time.Time) ([]Balance, error)
}

// YearResult is what the profit-and-loss accounts add up to in one
// financial year (a calendar year where none is set up), up to each of a
// report's dates, debit positive. A closed year's closing entry brings it
// back to zero.
type YearResult struct {
	Start, End time.Time
	Amounts    []int64
}
