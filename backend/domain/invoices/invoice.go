// Package invoices holds sales invoices: a draft that can be edited freely,
// issued once (numbered, dated, billing details frozen), after which it is
// fixed. Totals are worked out from the lines, never stored.
package invoices

import (
	"github.com/adirkuhn/commerceos/domain/fx"

	"context"
	"regexp"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotFound               = errs.New("INVOICE_NOT_FOUND", "invoice not found")
	ErrNotDraft               = errs.New("INVOICE_NOT_DRAFT", "only a draft invoice can be changed")
	ErrNoLines                = errs.New("INVOICE_NO_LINES", "an invoice needs at least one line")
	ErrLineVATMissing         = errs.New("INVOICE_LINE_VAT_MISSING", "every line needs a VAT code")
	ErrLineDescriptionMissing = errs.New("INVOICE_LINE_DESCRIPTION_MISSING", "every line needs a description")
	ErrLineQuantityZero       = errs.New("INVOICE_LINE_QUANTITY_ZERO", "a line's quantity cannot be zero")
	ErrBillToMissing          = errs.New("INVOICE_BILL_TO_MISSING", "an invoice needs someone to bill")
	ErrInvalidPaymentTerm     = errs.New("INVOICE_INVALID_PAYMENT_TERM", "the payment term is 0 to 365 days")
	ErrInvalidCurrency        = errs.New("INVOICE_INVALID_CURRENCY", "currency is a 3-letter code")
	ErrTooManyLines           = errs.New("INVOICE_TOO_MANY_LINES", "an invoice has at most 500 lines")
	ErrOrderAlreadyInvoiced   = errs.New("INVOICE_ORDER_ALREADY_INVOICED", "this order already has an invoice")
	ErrUnknownVATCode         = errs.New("INVOICE_UNKNOWN_VAT_CODE", "pick one of the shop's sales VAT codes")
	ErrInvalidLanguage        = errs.New("INVOICE_INVALID_LANGUAGE", "an invoice is written in en, nl or pt-BR")
	ErrNumberTaken            = errs.New("INVOICE_NUMBER_TAKEN", "another invoice already has the number this one would get; give its workflow a number format of its own")
)

// Languages are the languages an invoice can be written in.
var Languages = []string{"en", "nl", "pt-BR"}

func validLanguage(l string) bool {
	for _, x := range Languages {
		if x == l {
			return true
		}
	}
	return false
}

// MaxLines bounds an invoice's lines.
const MaxLines = 500

// MaxPaymentTermDays bounds the payment term.
const MaxPaymentTermDays = 365

// Status is where an invoice is in its life.
type Status string

const (
	Draft  Status = "draft"
	Issued Status = "issued"
)

// BillTo is who the invoice is addressed to. While a draft it follows the
// customer; issuing freezes it, as the invoice must keep saying what it
// said when it was sent.
type BillTo struct {
	Name      string
	Attention string
	Address1  string
	Address2  string
	Postcode  string
	City      string
	Country   string
	Email     string
	VATNumber string
}

// Line is one line of an invoice.
type Line struct {
	ID       string
	Position int
	// Description is what was sold, as printed.
	Description string
	// QuantityMilli is the quantity in thousandths (1500 is 1.5); negative
	// for something given back.
	QuantityMilli int64
	// UnitPriceMinor is the price of one unit in minor units, including
	// VAT when the invoice's prices do.
	UnitPriceMinor int64
	VATCodeID      *string
	// VATRateBasisPoints is the VAT code's rate when the line was saved.
	VATRateBasisPoints int
	ProductID          *string
	SKUID              *string
	LedgerAccountID    *string
}

// Amount is quantity x unit price, rounded half away from zero.
func (l Line) Amount() int64 { return roundDiv(l.QuantityMilli*l.UnitPriceMinor, 1000) }

// ZeroRatedLines counts the lines that charge an amount at 0% VAT or
// without a VAT code. A line of no amount (a text line, a free item) has
// no VAT either way and is not counted.
func (inv Invoice) ZeroRatedLines() int {
	n := 0
	for _, l := range inv.Lines {
		if l.Amount() != 0 && (l.VATCodeID == nil || l.VATRateBasisPoints == 0) {
			n++
		}
	}
	return n
}

// Invoice is a sales invoice.
type Invoice struct {
	ID       string
	TenantID string
	// Number is empty until issued.
	Number       string
	Status       Status
	CustomerID   *string
	SalesOrderID *string
	BillTo       BillTo
	// Reference is the customer's own reference, such as a PO number.
	Reference        string
	Currency         string
	PricesIncludeTax bool
	// Language of the printed invoice: en, nl or pt-BR.
	Language string
	// IssueDate may be chosen on a draft; issuing sets it to the day when
	// empty. DueDate is set when issued.
	IssueDate       *time.Time
	DueDate         *time.Time
	PaymentTermDays int
	// Notes are printed under the lines.
	Notes string
	// LayoutID is the layout it prints in; nil is the shop's default.
	LayoutID *string
	// RecurringID is the recurring invoice that made it, if one did.
	RecurringID *string
	// WorkflowID is the workflow it follows (its number series and
	// payment text); nil is the shop's default.
	WorkflowID *string
	// SenderIdentityID is the sender identity it goes out as
	// (domain/senders). On a draft nil follows its workflow's; issuing
	// fixes the one it goes out with (SenderFixed), and nil then is the
	// company profile.
	SenderIdentityID *string
	// PaymentText is the payment text as issued (FixPaymentText), so a
	// later change to the workflow leaves the invoice as sent. "" for a
	// draft, a credit note, and invoices issued before it was kept: their
	// text is filled in from the workflow when shown.
	PaymentText string
	// External: made outside the shop and recorded here (RecordExternal);
	// File is its original, if one was attached.
	External bool
	File     *ExternalFile
	// FXRateMicros is the exchange rate of an invoice in another currency
	// than the shop's: 1 unit of the shop's currency in millionths of
	// Currency. On a draft it is a rate typed in, or nil to take the one
	// of the issue date; issuing fixes it. nil in the shop's own currency.
	FXRateMicros *int64
	Lines        []Line
	// CreditsInvoiceID makes this a credit note for that invoice, whose
	// number is CreditsNumber (read only).
	CreditsInvoiceID *string
	CreditsNumber    string
	// Payments and CreditNotes (issued only) are read with the invoice;
	// they are saved on their own.
	Payments    []Payment
	CreditNotes []CreditNoteRef
	// RemindersSent is how many payment reminders went out (read only).
	RemindersSent int
	// SentAt is when it last went to the customer (read only, from its
	// sends); nil when it never did.
	SentAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// ValidateDraft checks what a draft must satisfy to be saved. A draft may
// be incomplete; Issue checks the rest.
func (i Invoice) ValidateDraft() error {
	if i.PaymentTermDays < 0 || i.PaymentTermDays > MaxPaymentTermDays {
		return ErrInvalidPaymentTerm
	}
	if !currencyPattern.MatchString(i.Currency) {
		return ErrInvalidCurrency
	}
	if !validLanguage(i.Language) {
		return ErrInvalidLanguage
	}
	if len(i.Lines) > MaxLines {
		return ErrTooManyLines
	}
	for _, l := range i.Lines {
		if l.QuantityMilli == 0 {
			return ErrLineQuantityZero
		}
	}
	return nil
}

// SetExchangeRate types in the rate a draft in another currency is issued
// at; nil takes the rate of its issue date.
func (i *Invoice) SetExchangeRate(micros *int64, now time.Time) error {
	if i.Status != Draft {
		return ErrNotDraft
	}
	if err := fx.CheckChosenRate(micros); err != nil {
		return err
	}
	i.FXRateMicros, i.UpdatedAt = micros, now
	return nil
}

// FixExchangeRate keeps the rate the issued invoice is booked at (see
// fx.Freeze); lookup finds the rate of its issue date.
func (i *Invoice) FixExchangeRate(shopCurrency string, lookup func() (int64, error)) error {
	rate, err := fx.Freeze(i.Currency, shopCurrency, i.FXRateMicros, lookup)
	if err != nil {
		return err
	}
	i.FXRateMicros = rate
	return nil
}

// Issue numbers and dates a complete draft: today unless a date was
// chosen, due after the payment term.
func (i *Invoice) Issue(number string, today time.Time) error {
	if err := i.complete(); err != nil {
		return err
	}
	issued := dateOf(today)
	if i.IssueDate != nil {
		issued = dateOf(*i.IssueDate)
	}
	due := issued.AddDate(0, 0, i.PaymentTermDays)
	i.Number, i.Status, i.IssueDate, i.DueDate = number, Issued, &issued, &due
	return nil
}

// complete checks a draft has all an issued invoice needs.
func (i Invoice) complete() error {
	if i.Status != Draft {
		return ErrNotDraft
	}
	if err := i.ValidateDraft(); err != nil {
		return err
	}
	if strings.TrimSpace(i.BillTo.Name) == "" {
		return ErrBillToMissing
	}
	if len(i.Lines) == 0 {
		return ErrNoLines
	}
	for _, l := range i.Lines {
		if strings.TrimSpace(l.Description) == "" {
			return ErrLineDescriptionMissing
		}
		if l.VATCodeID == nil {
			return ErrLineVATMissing
		}
	}
	return nil
}

// FixPaymentText keeps the payment text as issued with the invoice.
func (i *Invoice) FixPaymentText(text string) error {
	if i.Status != Issued {
		return ErrNotIssued
	}
	i.PaymentText = strings.TrimSpace(text)
	return nil
}

// RateTotal is the invoice's net and VAT at one rate.
type RateTotal struct {
	RateBasisPoints int
	Net             int64
	VAT             int64
}

// Totals are the invoice's amounts in minor units.
type Totals struct {
	Net    int64
	VAT    int64
	Gross  int64
	ByRate []RateTotal
}

// Totals adds the lines up per VAT rate, in the order rates first appear,
// and rounds the VAT once per rate.
func (i Invoice) Totals() Totals {
	var order []int
	sums := map[int]int64{}
	for _, l := range i.Lines {
		if _, ok := sums[l.VATRateBasisPoints]; !ok {
			order = append(order, l.VATRateBasisPoints)
		}
		sums[l.VATRateBasisPoints] += l.Amount()
	}
	var t Totals
	for _, rate := range order {
		sum := sums[rate]
		rt := RateTotal{RateBasisPoints: rate}
		if i.PricesIncludeTax {
			rt.VAT = roundDiv(sum*int64(rate), int64(10000+rate))
			rt.Net = sum - rt.VAT
		} else {
			rt.Net = sum
			rt.VAT = roundDiv(sum*int64(rate), 10000)
		}
		t.ByRate = append(t.ByRate, rt)
		t.Net += rt.Net
		t.VAT += rt.VAT
	}
	t.Gross = t.Net + t.VAT
	return t
}

// roundDiv divides, rounding half away from zero.
func roundDiv(n, d int64) int64 {
	if (n < 0) != (d < 0) {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Filter narrows a list of invoices.
type Filter struct {
	Status     Status
	CustomerID string
	// RecurringID narrows to the invoices one recurring invoice made.
	RecurringID string
	// Query matches the number, the billed name or the reference.
	Query string
	// External narrows to external invoices (true) or the shop's own
	// (false); nil lists both.
	External *bool
	// WithoutCreditNotes leaves credit notes out.
	WithoutCreditNotes bool
	// Page (from 1) and PerPage pick one page of the list; PerPage 0
	// means 500. Unlimited lists every match instead.
	Page, PerPage int
	Unlimited     bool
}

// Repository stores invoices, scoped to the tenant in ctx by RLS.
type Repository interface {
	Create(ctx context.Context, inv *Invoice) error
	Get(ctx context.Context, id string) (*Invoice, error)
	// Update replaces the invoice's fields and lines.
	Update(ctx context.Context, inv *Invoice) error
	Delete(ctx context.Context, id string) error
	// List lists the matches newest first: drafts, then by issue date
	// and number.
	List(ctx context.Context, f Filter) ([]Invoice, error)
	// Count counts the matches of f, ignoring its page.
	Count(ctx context.Context, f Filter) (int, error)
	FindBySalesOrder(ctx context.Context, salesOrderID string) (*Invoice, error)
	// NextNumber takes the next number of a series: the one numbered by
	// format (workflows.NumberFormat), in year (0 for a series that runs
	// on across years).
	NextNumber(ctx context.Context, format string, year int) (int, error)
	// PeekNumber is the number NextNumber would take, without taking it.
	PeekNumber(ctx context.Context, format string, year int) (int, error)
	AddPayment(ctx context.Context, p *Payment) error
	DeletePayment(ctx context.Context, invoiceID, paymentID string) error
	// BookPayment saves how a payment is booked: its bank transaction (and
	// how it was matched) or the account it was paid from.
	BookPayment(ctx context.Context, p Payment) error
}
