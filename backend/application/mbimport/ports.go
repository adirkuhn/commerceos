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
	Description     string
	QuantityMilli   int64
	UnitPriceMinor  int64
	VATCodeID       *string
	LedgerAccountID *string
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

// OrderMatch is the shop's order an invoice's reference names, with the
// invoice that order has ("" for none).
type OrderMatch struct {
	OrderID   string
	InvoiceID string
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
}

// Payment is money received or paid on a document.
type Payment struct {
	Date        time.Time
	AmountMinor int64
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

// Asset is a fixed asset; its accounts other than the asset account are
// the shop's fixed asset roles.
type Asset struct {
	Name           string
	AssetAccountID string
	PurchaseDate   time.Time
	CostMinor      int64
	ResidualMinor  int64
	LifeMonths     int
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
	RecordPurchase(ctx context.Context, in Purchase) (string, error)
	RecordPurchasePayment(ctx context.Context, documentID string, p Payment) error
	// FinancialAccount finds the bank account with the IBAN, or adds it.
	FinancialAccount(ctx context.Context, in FinancialAccount) (string, error)
	RecordTransaction(ctx context.Context, accountID string, in Transaction) (string, error)
	CreateAsset(ctx context.Context, in Asset) (string, error)
}
