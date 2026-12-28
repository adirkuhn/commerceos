// Package mbimport runs the one-off import of a Moneybird administration:
// the owner starts it with an API token, the scheduler works through its
// steps in the background, and a run that fails (Moneybird down, its rate
// limit) goes on later where it was.
package mbimport

import (
	"context"
	"encoding/json"
	"time"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// Reader reads one administration through Moneybird's API. It waits out
// Moneybird's rate limit itself; ErrTokenRejected (domain) reports a token
// Moneybird refuses.
type Reader interface {
	Administrations(ctx context.Context) ([]mbimport.Administration, error)
	// List reads every page of a list, such as "ledger_accounts".
	List(ctx context.Context, adminID, path string) ([]json.RawMessage, error)
	// Get reads one record, such as "contacts/123".
	Get(ctx context.Context, adminID, path string) (json.RawMessage, error)
	// SyncIDs lists every record of a kind, such as "sales_invoices".
	SyncIDs(ctx context.Context, adminID, kind string) ([]mbimport.Version, error)
	// SyncIDsIn lists the records of a kind dated in a period, as
	// mbimport.SyncPeriods writes it: for a kind Moneybird lists only
	// this year of unless asked (bank transactions).
	SyncIDsIn(ctx context.Context, adminID, kind, period string) ([]mbimport.Version, error)
	FetchByIDs(ctx context.Context, adminID, kind string, ids []mbimport.ID) ([]json.RawMessage, error)
	// Download reads a file in the administration, such as an invoice's
	// PDF: its bytes and content type.
	Download(ctx context.Context, adminID, path string) ([]byte, string, error)
}

// Source opens a Reader for a token.
type Source interface {
	Open(token string) Reader
}

// Sealer keeps the token encrypted at rest.
type Sealer interface {
	Seal(plain string) ([]byte, error)
	Open(sealed []byte) (string, error)
}

// Line is a document line as the shop takes it in.
type Line struct {
	Description    string
	QuantityMilli  int64
	UnitPriceMinor int64
	// UnitPriceE4 is the unit price to 4 decimals, in ten-thousandths;
	// UnitPriceMinor is it to the cent. Purchases keep the exact price.
	UnitPriceE4     int64
	VATCodeID       *string
	LedgerAccountID *string
	// NetMinor and VATMinor are what a sales line was charged in
	// Moneybird (mbimport.Charged), both set or both nil: kept as the
	// invoice line's amounts, not quantity x the unit price to the cent.
	// nil on a purchase line, which keeps its exact unit price.
	NetMinor *int64
	VATMinor *int64
}

// File is an attachment or an original.
type File struct {
	Name string
	Data []byte
}

// SalesInvoice is an invoice sent from Moneybird, kept with its number.
type SalesInvoice struct {
	CustomerID *string
	Number     string
	Date       time.Time
	DueDate    *time.Time
	Reference  string
	Currency   string
	// FXRateMicros is the rate Moneybird booked a document in another
	// currency at (fx: units of Currency per unit of the shop's); nil in
	// the shop's own currency.
	FXRateMicros     *int64
	PricesIncludeTax bool
	Lines            []Line
	Original         *File
	// SalesOrderID is the shop's order the invoice is for, when that order
	// is here too (OrdersByKeys); nil for none.
	SalesOrderID *string
}

// SaleCandidate is a sales invoice of a batch about to come in, as it is
// matched against the invoices stored already: its id in the
// administration, its number, currency and total incl. VAT (nil when not
// known).
type SaleCandidate struct {
	SourceID   mbimport.ID
	Number     string
	Currency   string
	TotalMinor *int64
}

// ExistingSale is the invoice already stored, from any source, that a
// sales invoice coming in is; Paid says it has payments.
type ExistingSale struct {
	InvoiceID string
	Paid      bool
}

// OrderMatch is the shop's order an invoice's reference names, with the
// invoice that order has ("" for none).
type OrderMatch struct {
	OrderID   string
	InvoiceID string
	// InvoiceCurrency and InvoiceGrossMinor are InvoiceID's currency and
	// total incl. VAT.
	InvoiceCurrency   string
	InvoiceGrossMinor int64
	// Several is true when more than one order has that number.
	Several bool
}

// Purchase is a purchase invoice or receipt, booked.
type Purchase struct {
	// Kind is "purchase_invoice" or "receipt".
	Kind             string
	SupplierID       *string
	Reference        string
	Date             time.Time
	DueDate          *time.Time
	Currency         string
	FXRateMicros     *int64 // see SalesInvoice
	PricesIncludeTax bool
	Lines            []Line
	Files            []File
	// Unbooked keeps the document to book by hand: Moneybird had not
	// processed it yet, so its books left it out.
	Unbooked bool
	// TotalMinor is its total incl. VAT as the administration has it;
	// nil when not known.
	TotalMinor *int64
}

// LinkedPurchase is what taking a purchase in onto a document already
// stored did.
type LinkedPurchase struct {
	// Booked: the document is booked (it was, or the purchase booked it).
	Booked bool
	// Payments: the document had payments already; the purchase's are
	// not added, so it is never paid twice.
	Payments bool
}

// Payment is money received or paid on a document.
type Payment struct {
	Date        time.Time
	AmountMinor int64
	// LedgerAccountID is the account a payment that did not pass the bank
	// was booked on (a lease, a loan, a write-off); nil waits on the
	// suspense account for its bank transaction.
	LedgerAccountID *string
	// SourceID is the payment's id in the administration Administration,
	// kept with the payment so it is recorded once ("" when not known).
	SourceID       string
	Administration string
}

// DocumentKind is what a payment pays: a sales invoice or an incoming
// document.
type DocumentKind string

const (
	SalesDocument    DocumentKind = "invoice"
	IncomingDocument DocumentKind = "incoming"
)

// TransactionPart is a part of a bank transaction to match: a document it
// paid (Amount positive, how much), or a category it was booked on (Amount
// with the transaction's sign).
type TransactionPart struct {
	Kind            DocumentKind
	DocumentID      string
	LedgerAccountID string
	AmountMinor     int64
}

// FinancialAccount is a bank account to find or add.
type FinancialAccount struct {
	Name     string
	IBAN     string
	Currency string
}

// Transaction is a bank transaction.
type Transaction struct {
	Date             time.Time
	AmountMinor      int64
	CounterpartyName string
	CounterpartyIBAN string
	Description      string
}

// TransactionCandidate is a bank transaction of a batch about to come in
// on account AccountID, as it is matched against the rows the account
// already has from a bank connection or a statement file.
type TransactionCandidate struct {
	SourceID  mbimport.ID
	AccountID string
	Transaction
}

// Asset is a fixed asset. Its depreciation and expense accounts are the
// shop's fixed asset roles when "".
type Asset struct {
	Name                  string
	AssetAccountID        string
	DepreciationAccountID string
	ExpenseAccountID      string
	PurchaseDate          time.Time
	CostMinor             int64
	ResidualMinor         int64
	LifeMonths            int
	// ProrateFirstMonth: the month it was bought writes off only its days.
	ProrateFirstMonth bool
}

// JournalEntry is a Moneybird journal document as the shop books it.
type JournalEntry struct {
	Date        time.Time
	Description string
	Lines       []JournalLine
}

// JournalLine is an amount on one of the shop's accounts: positive a
// debit, negative a credit; for the customer or supplier the Moneybird
// contact became, if any.
type JournalLine struct {
	AccountID   string
	AmountMinor int64
	Description string
	CustomerID  *string
	SupplierID  *string
}

// Targets take the records in, each through the shop's own use case, so
// an imported record is checked, stored, raised as an event and posted to
// the books like one made here. Each runs in its own tenant transaction.
type Targets interface {
	// Chart is the shop's chart of accounts; set is false before it is
	// set up.
	Chart(ctx context.Context) (accounts []ledger.Account, set bool, err error)
	AddAccount(ctx context.Context, a ledger.Account) (string, error)
	// SetUpChart starts the chart of a shop that has none, for Moneybird's
	// ledger accounts to come in on: an account per role. created is false
	// when the shop has a chart already.
	SetUpChart(ctx context.Context) (created bool, err error)
	// VATCodes are the shop's VAT codes and its own country.
	VATCodes(ctx context.Context) (codes []vat.Code, home string, err error)
	// AddVATCode adds a code a Moneybird rate needs, after the shop's
	// others.
	AddVATCode(ctx context.Context, c vat.Code) (string, error)
	Customers(ctx context.Context) ([]mbimport.Known, error)
	CreateCustomer(ctx context.Context, p mbimport.Party) (string, error)
	// MergeCustomer fills the customer's empty fields from the contact;
	// a field already filled here is never changed.
	MergeCustomer(ctx context.Context, id string, p mbimport.Party) error
	Suppliers(ctx context.Context) ([]mbimport.Known, error)
	CreateSupplier(ctx context.Context, p mbimport.Party) (string, error)
	// MergeSupplier fills the supplier's empty fields from the contact.
	MergeSupplier(ctx context.Context, id string, p mbimport.Party) error
	// OrdersByKeys finds the shop's orders by number or by their id where
	// they came from, for a batch of keys at once.
	OrdersByKeys(ctx context.Context, keys []string) (map[string]OrderMatch, error)
	// ExistingSales are the invoices already stored, from any source, that
	// a batch of sales invoices of the administration admin are, by the
	// sale's id: the one invoice with the same number and the same total
	// (domain/invoices MatchExisting); one read for the batch.
	ExistingSales(ctx context.Context, admin string, in []SaleCandidate) (map[mbimport.ID]ExistingSale, error)
	// LinkSale records that a sales invoice came in as the invoice
	// already stored, rather than being stored twice.
	LinkSale(ctx context.Context, invoiceID string) error
	RecordSalesInvoice(ctx context.Context, in SalesInvoice) (string, error)
	RecordInvoicePayment(ctx context.Context, invoiceID string, p Payment) error
	// AttachInvoiceOriginal adds the PDF to an invoice taken in before;
	// one that has an original keeps it.
	AttachInvoiceOriginal(ctx context.Context, invoiceID string, pdf []byte) error
	// ShopCurrency is the shop's own currency.
	ShopCurrency(ctx context.Context) (string, error)
	// KeepRate keeps the rate of currency on date (fx: per unit of the
	// shop's), so a payment in it books; a day that has a rate keeps it.
	KeepRate(ctx context.Context, currency string, date time.Time, rateMicros int64) error
	// Unpack is what of a document's attachment the shop keeps: the file,
	// the documents in a mail, or none; the error says why a file can't be
	// kept, kind what it is.
	Unpack(name, contentType string, data []byte) (files []File, kind string, err error)
	// ExistingPurchase is the document already stored, from any source,
	// that the purchase (sourceID in administration admin) is: the same
	// files, or the same supplier and reference with the same total
	// (domain/incoming MatchExisting); "" for none.
	ExistingPurchase(ctx context.Context, admin string, sourceID mbimport.ID, in Purchase) (string, error)
	// LinkPurchase takes the purchase in onto that document instead of
	// storing it again: a draft fills its empty fields (its lines when it
	// has none) from it and is booked as the purchase was; a booked one
	// stays as it is.
	LinkPurchase(ctx context.Context, documentID string, in Purchase) (LinkedPurchase, error)
	RecordPurchase(ctx context.Context, in Purchase) (string, error)
	RecordPurchasePayment(ctx context.Context, documentID string, p Payment) error
	// FinancialAccount finds the bank account with the IBAN, or adds it.
	FinancialAccount(ctx context.Context, in FinancialAccount) (string, error)
	RecordTransaction(ctx context.Context, accountID string, in Transaction) (string, error)
	// ExistingTransactions are the rows already on the accounts, from a
	// bank connection or a statement file, that transactions of a batch
	// are (domain/banking MatchExisting, one to one), by their id: one
	// read per account for the batch.
	ExistingTransactions(ctx context.Context, in []TransactionCandidate) (map[mbimport.ID]string, error)
	// AdoptTransaction takes a transaction in as the row already stored
	// that it is, rather than adding a second one.
	AdoptTransaction(ctx context.Context, transactionID string) error
	// TransactionMatched says the transaction is matched with anything
	// already (by an earlier run, or by hand).
	TransactionMatched(ctx context.Context, transactionID string) (bool, error)
	// MatchRecorded matches the transaction with the document's payment of
	// p's day and amount that waits for it; false when none waits.
	MatchRecorded(ctx context.Context, transactionID string, kind DocumentKind, documentID string, p Payment) (bool, error)
	// MatchPart matches part of the transaction with a document (paying it)
	// or a category.
	MatchPart(ctx context.Context, transactionID string, part TransactionPart) error
	// FillPurchaseCategories gives a document's lines without a category
	// the one accounts has for their position; it returns how many changed.
	FillPurchaseCategories(ctx context.Context, documentID string, accounts map[int]string) (int, error)
	// BookPurchasePaymentOn books the document's payment of p's day and
	// amount that waits for its bank transaction on p's account instead;
	// false when none waits.
	BookPurchasePaymentOn(ctx context.Context, documentID string, p Payment) (bool, error)
	CreateAsset(ctx context.Context, in Asset) (string, error)
	// PostJournalEntry books an entry Moneybird had booked by hand, as one
	// typed in here; it returns the journal entry's id.
	PostJournalEntry(ctx context.Context, in JournalEntry) (string, error)
	// UpdateAsset brings an asset taken in before in line with in: its
	// accounts and how its first month is written off.
	UpdateAsset(ctx context.Context, id string, in Asset) error
}
