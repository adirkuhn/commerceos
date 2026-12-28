// Package invoices holds sales invoices: a draft that can be edited freely,
// issued once (numbered, dated, billing details frozen), after which it is
// fixed. Totals are worked out from the lines, never stored.
package invoices

import (
	"github.com/adirkuhn/commerceos/domain/fx"

	"context"
	"fmt"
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
	ErrOrderFullyRefunded     = errs.New("INVOICE_ORDER_FULLY_REFUNDED", "every item of this order was refunded: there is nothing to invoice")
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
	// NetMinor and VATMinor are the amounts a line copied from a sales
	// order line was charged there (SetCopied): its net and its VAT, both
	// set or both nil. They are the line's amounts, not quantity x unit
	// price: the order rounded its VAT per line. nil on a line typed by
	// hand, which is worked out as Amount says.
	NetMinor *int64
	VATMinor *int64
}

// Amount is quantity x unit price, rounded half away from zero: the
// amount of a line typed by hand. A copied line's amount is AmountAt.
func (l Line) Amount() int64 { return roundDiv(l.QuantityMilli*l.UnitPriceMinor, 1000) }

// Copied says the line carries the amounts it was charged on its order.
func (l Line) Copied() bool { return l.NetMinor != nil && l.VATMinor != nil }

// SetCopied keeps the amounts an order line was charged (net and VAT) as
// the line's, and the unit price that shows them (amount / quantity, to
// the cent) for a by-hand edit to start from. pricesIncludeTax is how
// the invoice shows its prices.
func (l *Line) SetCopied(net, vat int64, pricesIncludeTax bool) {
	n, v := net, vat
	l.NetMinor, l.VATMinor = &n, &v
	l.UnitPriceMinor = l.copiedUnitPrice(pricesIncludeTax)
}

func (l Line) copiedUnitPrice(pricesIncludeTax bool) int64 {
	if l.QuantityMilli == 0 {
		return l.AmountAt(pricesIncludeTax)
	}
	return roundDiv(l.AmountAt(pricesIncludeTax)*1000, l.QuantityMilli)
}

// AmountAt is the line's total as shown: VAT included when the invoice's
// prices include it. A copied line's is its stored amounts; any other's
// quantity x unit price (Amount).
func (l Line) AmountAt(pricesIncludeTax bool) int64 {
	if !l.Copied() {
		return l.Amount()
	}
	if pricesIncludeTax {
		return *l.NetMinor + *l.VATMinor
	}
	return *l.NetMinor
}

// LineAmount is a line's total as the invoice shows it (AmountAt).
func (i Invoice) LineAmount(l Line) int64 { return l.AmountAt(i.PricesIncludeTax) }

// UnitPriceE4 is the unit price shown, in ten-thousandths of the currency
// (1.83 is 18300), always to the cent (#338): a copied line's amount over
// its quantity, rounded (9.55 / 3 shows 3.18, the line still totals the
// 9.55 charged); any other line's unit price. Ten-thousandths keep the
// shape documents share with incoming ones, which do show 3 or 4 decimals.
func (l Line) UnitPriceE4(pricesIncludeTax bool) int64 {
	if !l.Copied() || l.QuantityMilli == 0 {
		return l.UnitPriceMinor * 100
	}
	return l.copiedUnitPrice(pricesIncludeTax) * 100
}

// DecimalE4 writes an amount in ten-thousandths of the currency as a
// decimal with 2 to 4 decimals, as many as it has: 18260 is "1.826".
func DecimalE4(e4 int64) string {
	sign := ""
	if e4 < 0 {
		sign, e4 = "-", -e4
	}
	frac := strings.TrimRight(fmt.Sprintf("%04d", e4%10000), "0")
	for len(frac) < 2 {
		frac += "0"
	}
	return fmt.Sprintf("%s%d.%s", sign, e4/10000, frac)
}

// KeepCopied is next, a line as saved again, keeping prev's copied
// amounts when it is the same line unchanged in what makes its amount:
// quantity, unit price and VAT code. Edited by hand in any of these, the
// line is worked out again from quantity x unit price. The unit price is
// unchanged when it is the copied line's either without or with VAT: the
// editor may send the one it loaded, from before "prices include VAT" was
// switched (#340), and switching must never change a copied line's amounts.
func KeepCopied(prev, next Line) Line {
	next.NetMinor, next.VATMinor = nil, nil
	if !prev.Copied() || prev.QuantityMilli != next.QuantityMilli || !prev.copiedPrice(next.UnitPriceMinor) ||
		!sameID(prev.VATCodeID, next.VATCodeID) {
		return next
	}
	net, vat := *prev.NetMinor, *prev.VATMinor
	next.NetMinor, next.VATMinor = &net, &vat
	return next
}

// copiedPrice: price is this copied line's unit price, as stored or as
// shown the other way (without or with VAT).
func (l Line) copiedPrice(price int64) bool {
	return price == l.UnitPriceMinor || price == l.copiedUnitPrice(false) || price == l.copiedUnitPrice(true)
}

func sameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// ZeroRatedLines counts the lines that charge an amount at 0% VAT or
// without a VAT code: lines that were expected to carry VAT. A line at a
// code in onPurpose (zero-rated for a reason: export, reverse charge,
// exempt) is meant to carry none and is not counted, nor is a line of no
// amount (a text line, a free item), which has no VAT either way.
func (inv Invoice) ZeroRatedLines(onPurpose map[string]bool) int {
	n := 0
	for _, l := range inv.Lines {
		if inv.LineAmount(l) == 0 {
			continue
		}
		if l.VATCodeID == nil || (l.VATRateBasisPoints == 0 && !onPurpose[*l.VATCodeID]) {
			n++
		}
	}
	return n
}

// Invoice is a sales invoice.
type Invoice struct {
	ID       string
	TenantID string
	// Number is empty until issued; a draft reopened from issued keeps
	// its number (NumberKept).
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
	// CreditedRefunds are, on a credit note, the order refunds it credits
	// (read only, #295).
	CreditedRefunds []CreditedRefund
	// LinesEdited: a draft made from an order whose lines the shop
	// changed by hand; it is no longer made again from its order when the
	// order is refunded (RefreshableFromOrder).
	LinesEdited bool
	// RefundReview: a refund of its order was recorded while it was such
	// a draft, and is not in its lines; the shop is to check them.
	RefundReview bool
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
// chosen, due after the payment term. A reopened draft (NumberKept) is
// issued again under the number it keeps; number is not taken then.
func (i *Invoice) Issue(number string, today time.Time) error {
	if err := i.complete(); err != nil {
		return err
	}
	if i.NumberKept() {
		number = i.Number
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

// Totals adds the lines up per VAT rate, in the order rates first appear.
// Lines copied from an order count with the net and VAT they were charged,
// as stored; the lines typed by hand are summed per rate and their VAT
// rounded once for the rate.
func (i Invoice) Totals() Totals {
	var order []int
	sums := map[int]int64{}
	copied := map[int]RateTotal{}
	for _, l := range i.Lines {
		rate := l.VATRateBasisPoints
		if _, ok := sums[rate]; !ok {
			order = append(order, rate)
			sums[rate] = 0
		}
		if l.Copied() {
			c := copied[rate]
			c.Net += *l.NetMinor
			c.VAT += *l.VATMinor
			copied[rate] = c
			continue
		}
		sums[rate] += l.Amount()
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
		rt.Net += copied[rate].Net
		rt.VAT += copied[rate].VAT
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
	// RulePaymentFailed narrows to the invoices an order rule issued but
	// could not record their order's payment on (#121), as long as they
	// have no payment and are not credited: the shop records it by hand.
	RulePaymentFailed bool
	// Page (from 1) and PerPage pick one page of the list; PerPage 0
	// means 500. Unlimited lists every match instead.
	Page, PerPage int
	Unlimited     bool
}

// Repository stores invoices, scoped to the tenant in ctx by RLS.
type Repository interface {
	Create(ctx context.Context, inv *Invoice) error
	Get(ctx context.Context, id string) (*Invoice, error)
	// GetForUpdate is Get holding the invoice's row until the transaction
	// ends: a reopen, a payment and a send of one invoice take turns, so
	// each decides on what the one before it left.
	GetForUpdate(ctx context.Context, id string) (*Invoice, error)
	// Update replaces the invoice's fields and lines.
	Update(ctx context.Context, inv *Invoice) error
	Delete(ctx context.Context, id string) error
	// List lists the matches newest first: drafts, then by issue date
	// and number.
	List(ctx context.Context, f Filter) ([]Invoice, error)
	// Count counts the matches of f, ignoring its page.
	Count(ctx context.Context, f Filter) (int, error)
	// StatePage is the ids of one page (f.Page from 1, f.PerPage; 0 means
	// 500, Unlimited is ignored) of the issued invoices, not credit notes,
	// matching f that are in state on today, in List's order, and the
	// number of them all. The store works the state out as Settlement
	// does, without reading the invoices in full (#300).
	StatePage(ctx context.Context, f Filter, state PaymentState, today time.Time) (ids []string, total int, err error)
	// ListByIDs reads the invoices in full, in the order of ids; an id
	// not found is left out.
	ListByIDs(ctx context.Context, ids []string) ([]Invoice, error)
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
