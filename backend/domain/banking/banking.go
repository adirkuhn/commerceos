// Package banking is where a shop's money is: financial accounts (a bank
// account, the cash till, a card, a payment provider's balance) and the
// transactions on them, read from statement files or typed in by hand.
// An account's balance is its opening balance plus its transactions.
package banking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotFound            = errs.New("BANK_ACCOUNT_NOT_FOUND", "financial account not found")
	ErrTransactionNotFound = errs.New("BANK_TRANSACTION_NOT_FOUND", "transaction not found")
	ErrNameRequired        = errs.New("BANK_ACCOUNT_NAME_REQUIRED", "an account needs a name of at most 80 characters")
	ErrInvalidKind         = errs.New("BANK_ACCOUNT_INVALID_KIND", "an account is a bank account, cash, a card or a payment provider")
	ErrInvalidProvider     = errs.New("BANK_ACCOUNT_INVALID_PROVIDER", "a payment provider account names its provider: stripe, revolut, woo or other")
	ErrInvalidIBAN         = errs.New("BANK_ACCOUNT_INVALID_IBAN", "the IBAN is not valid; only a bank account has one")
	ErrIBANTaken           = errs.New("BANK_ACCOUNT_IBAN_TAKEN", "another account already has this IBAN")
	ErrInvalidCurrency     = errs.New("BANK_ACCOUNT_INVALID_CURRENCY", "the currency is a three-letter code")
	ErrCurrencyLocked      = errs.New("BANK_ACCOUNT_CURRENCY_LOCKED", "the currency cannot change once the account has transactions")
	ErrHasTransactions     = errs.New("BANK_ACCOUNT_HAS_TRANSACTIONS", "an account with transactions cannot be deleted; make it inactive instead")
	ErrHasBookings         = errs.New("BANK_ACCOUNT_HAS_BOOKINGS", "this account has bookings in the ledger, so it cannot be deleted; make it inactive instead")
	ErrInactive            = errs.New("BANK_ACCOUNT_INACTIVE", "the account is inactive")
	ErrAmountZero          = errs.New("BANK_TRANSACTION_AMOUNT_ZERO", "a transaction has an amount other than zero")
	ErrDateRequired        = errs.New("BANK_TRANSACTION_DATE_REQUIRED", "a transaction needs its date")
	ErrDateInFuture        = errs.New("BANK_TRANSACTION_DATE_IN_FUTURE", "a transaction cannot be dated in the future")
	ErrTextTooLong         = errs.New("BANK_TRANSACTION_TEXT_TOO_LONG", "a transaction's texts are at most 500 characters")
	ErrNotManual           = errs.New("BANK_TRANSACTION_NOT_MANUAL", "only a transaction typed in by hand can be changed or deleted")
	ErrNoMapping           = errs.New("BANK_IMPORT_NEEDS_MAPPING", "this CSV is not a known format; map its columns first")
	ErrInvalidMapping      = errs.New("BANK_IMPORT_INVALID_MAPPING", "the CSV column mapping is incomplete or invalid")
	ErrUnreadableFile      = errs.New("BANK_IMPORT_UNREADABLE", "the file is not a statement this can read (CAMT, MT940, Revolut CSV or a mapped CSV)")
	ErrFileTooLarge        = errs.New("BANK_IMPORT_FILE_TOO_LARGE", "a statement file can be at most 10 MB")
	ErrRowUnreadable       = errs.NewWithCause("BANK_IMPORT_ROW_UNREADABLE", "a row of the file could not be read")
	ErrNoAccountForFile    = errs.New("BANK_IMPORT_NO_ACCOUNT", "no account has the IBAN the file names; choose the account")
	ErrAccountMismatch     = errs.New("BANK_IMPORT_ACCOUNT_MISMATCH", "the file is for another account than the one chosen")
	ErrCurrencyMismatch    = errs.New("BANK_IMPORT_CURRENCY_MISMATCH", "the file holds transactions in another currency than the account's")
	ErrNothingToImport     = errs.New("BANK_IMPORT_EMPTY", "the file holds no transactions")
	ErrImportNotFound      = errs.New("BANK_IMPORT_NOT_FOUND", "import not found")
	ErrTransactionMatched  = errs.New("BANK_TRANSACTION_MATCHED", "a matched transaction cannot be changed or deleted; undo its matches first")
	ErrImportInUse         = errs.New("BANK_IMPORT_IN_USE", "some of this import's transactions are already dealt with; it cannot be undone")
)

// Kind is what an account is.
type Kind string

const (
	KindBank            Kind = "bank"
	KindCash            Kind = "cash"
	KindCard            Kind = "card"
	KindPaymentProvider Kind = "payment_provider"
)

// Provider is a payment provider whose balance an account holds.
type Provider string

const (
	ProviderStripe  Provider = "stripe"
	ProviderRevolut Provider = "revolut"
	ProviderWoo     Provider = "woo"
	ProviderOther   Provider = "other"
)

// Source is where a transaction came from.
type Source string

const (
	SourceFile   Source = "file"
	SourceManual Source = "manual"
	SourceAPI    Source = "api"
)

const (
	maxName = 80
	maxText = 500
)

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// Account is a financial account.
type Account struct {
	ID       string
	TenantID string
	Name     string
	Kind     Kind
	// Provider is set for a payment provider only.
	Provider Provider
	// IBAN is a bank account's, normalised; "" for other kinds.
	IBAN                string
	Currency            string
	Active              bool
	OpeningBalanceMinor int64
	OpeningDate         *time.Time
	// LedgerAccountID is the liquid-assets account it is booked on; nil
	// until the shop's chart is set up.
	LedgerAccountID *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Summary is an account with what is worked out from the books and its
// transactions.
type Summary struct {
	Account
	// BalanceMinor is what the account holds: its ledger account's
	// balance in the books when it has one, so it equals the balance
	// sheet; else its opening balance plus what moved since it started.
	BalanceMinor int64
	// StatementBalanceMinor is the opening balance plus the account's
	// own transactions, for an account booked on a ledger account that
	// has transactions; nil otherwise. Where it differs from BalanceMinor
	// part of the statement is not booked (yet).
	StatementBalanceMinor *int64
	// MissingOpeningMinor and UnbookedMinor split what the statement says
	// more than the books (#327): the part from before the books start
	// that no opening balance entry covers, and the rest -- transactions
	// since the start not booked (yet). Zero without a statement balance.
	MissingOpeningMinor int64
	UnbookedMinor       int64
	// Transactions counts the account's own transactions, the payments
	// booked straight on its ledger account and the transfers to it from
	// other accounts (a provider's payouts).
	Transactions int
	LastImportAt *time.Time
}

// Figures are what an account's summary is worked out from.
type Figures struct {
	// LedgerMinor is the balance of the account's ledger account from
	// the day the books start, the opening balance entry included; nil
	// when it has no ledger account.
	LedgerMinor *int64
	// StatementMinor sums its transactions from its opening date on.
	StatementMinor int64
	// BeforeStartMinor is the part of StatementMinor dated before the
	// books start; OpeningEntryMinor what the books' opening balance
	// entries put on its ledger account (#327).
	BeforeStartMinor  int64
	OpeningEntryMinor int64
	// SinceStartMinor sums its transactions less the transfers out of it
	// to other accounts, both from the day its opening balance is dated:
	// its opening date, else the books' start.
	SinceStartMinor int64
	// Statements counts its own transactions; Booked the payments booked
	// straight on its ledger account and the transfers to it.
	Statements, Booked int
}

// NewSummary works out an account's balances from its figures.
func NewSummary(a Account, f Figures, lastImportAt *time.Time) Summary {
	s := Summary{Account: a, Transactions: f.Statements + f.Booked, LastImportAt: lastImportAt}
	if f.LedgerMinor == nil {
		s.BalanceMinor = a.OpeningBalanceMinor + f.SinceStartMinor
		return s
	}
	s.BalanceMinor = *f.LedgerMinor
	if f.Statements > 0 {
		st := a.OpeningBalanceMinor + f.StatementMinor
		s.StatementBalanceMinor = &st
		s.MissingOpeningMinor = a.OpeningBalanceMinor + f.BeforeStartMinor - f.OpeningEntryMinor
		s.UnbookedMinor = st - s.BalanceMinor - s.MissingOpeningMinor
	}
	return s
}

// AccountInput is an account as entered.
type AccountInput struct {
	Name                string
	Kind                Kind
	Provider            Provider
	IBAN                string
	Currency            string
	Active              bool
	OpeningBalanceMinor int64
	OpeningDate         *time.Time
}

// NewAccount makes an account from its input.
func NewAccount(tenantID string, in AccountInput, now time.Time) (*Account, error) {
	a := &Account{TenantID: tenantID, CreatedAt: now}
	if err := a.Revise(in, false, now); err != nil {
		return nil, err
	}
	return a, nil
}

// Revise replaces the account's details. hasTransactions locks the kind
// and currency. On a refusal the account is left as it was.
func (a *Account) Revise(in AccountInput, hasTransactions bool, now time.Time) error {
	name := strings.TrimSpace(in.Name)
	iban := bank.NormalizeIBAN(in.IBAN)
	cur := strings.ToUpper(strings.TrimSpace(in.Currency))
	switch {
	case name == "" || utf8.RuneCountInString(name) > maxName:
		return ErrNameRequired
	case in.Kind != KindBank && in.Kind != KindCash && in.Kind != KindCard && in.Kind != KindPaymentProvider:
		return ErrInvalidKind
	case (in.Kind == KindPaymentProvider) != (in.Provider != ""):
		return ErrInvalidProvider
	case in.Provider != "" && in.Provider != ProviderStripe && in.Provider != ProviderRevolut && in.Provider != ProviderWoo && in.Provider != ProviderOther:
		return ErrInvalidProvider
	case iban != "" && (in.Kind != KindBank || !bank.ValidIBAN(iban)):
		return ErrInvalidIBAN
	case !currencyCode.MatchString(cur):
		return ErrInvalidCurrency
	case hasTransactions && (cur != a.Currency || in.Kind != a.Kind):
		return ErrCurrencyLocked
	}
	var opening *time.Time
	if in.OpeningDate != nil {
		d := dateOf(*in.OpeningDate)
		opening = &d
	}
	a.Name, a.Kind, a.Provider, a.IBAN, a.Currency = name, in.Kind, in.Provider, iban, cur
	a.Active, a.OpeningBalanceMinor, a.OpeningDate, a.UpdatedAt = in.Active, in.OpeningBalanceMinor, opening, now
	return nil
}

// Transaction is money in (positive) or out (negative) of an account.
type Transaction struct {
	ID               string
	TenantID         string
	AccountID        string
	BookingDate      time.Time
	ValueDate        *time.Time
	AmountMinor      int64
	CounterpartyName string
	CounterpartyIBAN string
	Description      string
	BankReference    string
	Source           Source
	ImportID         *string
	// DedupeKey finds a row a statement already brought in; "" for one
	// typed in by hand.
	DedupeKey string
	// Format is, on a row a statement file brought, the file's format
	// (its import's): read with the row where a match needs it, else "".
	Format string
	// Provider is, on a row a live connection brought, the connection's
	// provider (its import's): read with the row where a match needs it,
	// else "". "" too on a row read before providers were recorded.
	Provider FeedProvider
	// BookkeepingImport is, on a row typed in ("manual"), whether a
	// bookkeeping import brought it (it holds that import's link) rather
	// than someone typing it: read with the row where a match needs it.
	BookkeepingImport bool
	// PayoutOf is, on a fee a payment provider kept, the payout (a bank
	// transaction) it was booked with; nil on any other transaction.
	PayoutOf *string
	// LinkedMinor is how much of the amount is matched (with its sign),
	// worked out from the payments and allocations that point at it.
	LinkedMinor int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TransactionInput is a transaction typed in by hand.
type TransactionInput struct {
	BookingDate      time.Time
	AmountMinor      int64
	CounterpartyName string
	CounterpartyIBAN string
	Description      string
}

// NewManual makes a transaction typed in by hand on the account.
func NewManual(a Account, in TransactionInput, today time.Time) (*Transaction, error) {
	if !a.Active {
		return nil, ErrInactive
	}
	t := &Transaction{TenantID: a.TenantID, AccountID: a.ID, Source: SourceManual, CreatedAt: today}
	if err := t.Revise(in, today); err != nil {
		return nil, err
	}
	return t, nil
}

// Revise changes a transaction typed in by hand.
func (t *Transaction) Revise(in TransactionInput, today time.Time) error {
	if t.Source != SourceManual {
		return ErrNotManual
	}
	name, desc := strings.TrimSpace(in.CounterpartyName), strings.TrimSpace(in.Description)
	iban := bank.NormalizeIBAN(in.CounterpartyIBAN)
	switch {
	case in.AmountMinor == 0:
		return ErrAmountZero
	case in.BookingDate.IsZero():
		return ErrDateRequired
	case dateOf(in.BookingDate).After(dateOf(today)):
		return ErrDateInFuture
	case utf8.RuneCountInString(name) > maxText || utf8.RuneCountInString(desc) > maxText:
		return ErrTextTooLong
	case iban != "" && !bank.ValidIBAN(iban):
		return ErrInvalidIBAN
	}
	t.BookingDate, t.AmountMinor = dateOf(in.BookingDate), in.AmountMinor
	t.CounterpartyName, t.CounterpartyIBAN, t.Description, t.UpdatedAt = name, iban, desc, today
	return nil
}

// CanDelete reports whether the transaction may be deleted.
func (t Transaction) CanDelete() error {
	if t.Source != SourceManual {
		return ErrNotManual
	}
	return nil
}

// FromEntries turns a statement's entries into the account's
// transactions, each with the key that finds it again on a later import
// of the same rows: the bank's own reference when it gives one, else the
// row's date, amount, counterparty account and text, numbered when the
// same row occurs more than once.
func FromEntries(a Account, entries []bankfile.Entry, now time.Time) []Transaction {
	seen := map[string]int{}
	out := make([]Transaction, 0, len(entries))
	for _, e := range entries {
		iban := bank.NormalizeIBAN(e.ContraAccount)
		desc := clip(strings.Join(strings.Fields(e.Message), " "))
		var raw string
		if e.TransactionID != "" {
			raw = "ref|" + e.TransactionID
		} else {
			raw = fmt.Sprintf("row|%s|%d|%s|%s", dateOf(e.Date).Format(time.DateOnly), e.Amount, iban, desc)
		}
		seen[raw]++
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", raw, seen[raw])))
		t := Transaction{
			TenantID: a.TenantID, AccountID: a.ID, BookingDate: dateOf(e.Date), AmountMinor: e.Amount,
			CounterpartyName: clip(strings.TrimSpace(e.ContraName)), CounterpartyIBAN: iban, Description: desc,
			BankReference: clip(e.TransactionID), Source: SourceFile, DedupeKey: hex.EncodeToString(sum[:]),
			CreatedAt: now, UpdatedAt: now,
		}
		if e.ValueDate != nil {
			v := dateOf(*e.ValueDate)
			t.ValueDate = &v
		}
		out = append(out, t)
	}
	return out
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= maxText {
		return s
	}
	return string([]rune(s)[:maxText])
}

// Import is one reading of a statement file into an account.
type Import struct {
	ID        string
	TenantID  string
	AccountID string
	Format    string
	// Provider is, on what a live connection read, the connection's
	// provider; "" on a file.
	Provider FeedProvider
	FileName string
	Added    int
	Skipped  int
	// Adopted counts rows that were already on the account from another
	// source: the stored row took this source's key instead.
	Adopted   int
	CreatedBy *string
	CreatedAt time.Time
}

// Filter narrows a transaction list.
type Filter struct {
	AccountID string
	From, To  *time.Time
	// Direction is "in", "out" or "" for both.
	Direction string
	Text      string
	// State narrows to unmatched, partly or matched transactions; "open"
	// is any not fully matched.
	State   string
	Page    int
	PerPage int
}

// State is how far the transaction is matched.
func (t Transaction) State() MatchState { return State(t.AmountMinor, t.LinkedMinor) }

// OpenMinor is what is still to be matched, with the transaction's sign.
func (t Transaction) OpenMinor() int64 { return t.AmountMinor - t.LinkedMinor }

// CheckChange refuses changing or deleting a matched transaction: undo
// its matches first.
func (t Transaction) CheckChange() error {
	if t.LinkedMinor != 0 {
		return ErrTransactionMatched
	}
	return nil
}

// Repository keeps accounts, transactions, imports and CSV mappings.
// Every call runs in the caller's tenant transaction.
type Repository interface {
	ListAccounts(ctx context.Context) ([]Summary, error)
	GetAccount(ctx context.Context, id string) (*Summary, error)
	// AccountByIBAN is nil when no account has it.
	AccountByIBAN(ctx context.Context, iban string) (*Account, error)
	CreateAccount(ctx context.Context, a *Account) error
	UpdateAccount(ctx context.Context, a *Account) error
	DeleteAccount(ctx context.Context, id string) error
	// HasBookings tells whether the ledger account made for the account
	// (the one deleting the account would remove) has journal lines.
	HasBookings(ctx context.Context, id string) (bool, error)
	// LinkLedger books the account on a liquid-assets ledger account:
	// for the first bank and cash accounts the chart's own bank and cash
	// accounts, else a new one. It does nothing before the chart is set
	// up, or when the account is already linked.
	LinkLedger(ctx context.Context, a *Account) error

	ListTransactions(ctx context.Context, f Filter) ([]Transaction, int, error)
	GetTransaction(ctx context.Context, id string) (*Transaction, error)
	CreateTransaction(ctx context.Context, t *Transaction) error
	UpdateTransaction(ctx context.Context, t *Transaction) error
	DeleteTransaction(ctx context.Context, id string) error
	// AddImported writes the import, gives each adopted row its incoming
	// key, and adds those of ts not already on the account; it returns
	// those it added. imp.Skipped comes in as the rows the caller already
	// left out as known, and goes out with those found on writing too.
	AddImported(ctx context.Context, imp *Import, ts []Transaction, adopt []Adoption) ([]Transaction, error)
	ListImports(ctx context.Context, accountID string, limit int) ([]Import, error)
	// GetImport finds an import by id.
	GetImport(ctx context.Context, id string) (*Import, error)
	// DeleteImport removes an import with the transactions it brought in;
	// ErrImportInUse when one of them is matched.
	DeleteImport(ctx context.Context, id string) error

	// Mapping is nil when the account has none.
	Mapping(ctx context.Context, accountID string) (*bankfile.CSVMapping, error)
	SaveMapping(ctx context.Context, accountID string, m bankfile.CSVMapping) error
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
