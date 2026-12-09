// Package quotes is a saved B2B price quote: dated lines of SKUs with the
// price agreed for each, kept as-is once saved -- reopening a quote shows
// what was offered, not today's price.
package quotes

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/vat"
)

const (
	MaxLines           = 500
	maxReferenceLength = 200
	fullDiscount       = 10000
)

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// Line is one SKU on a quote, or a free line (no SKU) such as
// "Installation" with its own description and VAT code.
// UnitPriceMinorUnits is the price offered, stored -- not recomputed from
// the catalog.
type Line struct {
	ProductID           string
	SKUID               string
	Quantity            int64
	UnitPriceMinorUnits int64
	// Description is a free line's; empty for a SKU line.
	Description string
	// VATCodeID is a free line's VAT code. On a product line it is
	// another code than the product's, nil keeping the product's.
	VATCodeID *string
	// LedgerAccountID is the revenue account the line is booked to (its
	// category); nil books it to the shop's sales account.
	LedgerAccountID *string
}

// IsFree reports a line with no product.
func (l Line) IsFree() bool { return l.SKUID == "" }

// VATRate is the line's VAT rate in basis points: its own VAT code's, else
// productRate (its product's rate; ignored for a free line, which always
// has a code).
func (l Line) VATRate(codes []vat.Code, productRate int) int {
	if l.VATCodeID != nil {
		for _, c := range codes {
			if c.ID == *l.VATCodeID {
				return c.RateBasisPoints
			}
		}
	}
	return productRate
}

// CustomerRef is the customer a quote is for. Only ID is stored; Name and
// Email are filled in when the quote is read, for display.
type CustomerRef struct {
	ID    string
	Name  string
	Email string
}

type Quote struct {
	ID       string
	TenantID string
	// Customer is nil for a quote without one.
	Customer *CustomerRef
	// Number is the shop's running quote number (see Reference), given
	// when the quote is made final; 0 while it is a draft.
	Number int64
	// ReferenceText is what the quote is about, in the shop's words
	// ("Catering 12 June"); optional.
	ReferenceText string
	// QuoteDate is the quote's date; ValidUntil, when set, is the last day
	// the offer stands.
	QuoteDate  time.Time
	ValidUntil *time.Time
	// PricesIncludeTax says the lines' prices include VAT.
	PricesIncludeTax bool
	// DiscountBasisPoints is the discount the quote was built with (3000 =
	// 30%), so reopening it shows the same starting point.
	DiscountBasisPoints int
	// CurrencyCode is "" only for a quote without lines.
	CurrencyCode string
	Lines        []Line
	// LayoutID is the layout it prints in; nil is the shop's default.
	LayoutID *string
	// SenderIdentityID is the sender identity it goes out as
	// (domain/senders). On a draft nil follows its workflow's; making it
	// final fixes the one it goes out with, and nil then is the company
	// profile.
	SenderIdentityID *string
	// SentAt is when the quote last went to its customer (read from its
	// sends); nil when it never did.
	SentAt *time.Time
	// Answer is the customer's online answer ("" while none), and
	// LinkExpiresAt when its online link runs out (nil without one); both
	// read from its online answering (see Online).
	Answer        Answer
	LinkExpiresAt *time.Time
	CreatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Input is a quote's editable content -- what both creating and saving
// over an existing quote take.
type Input struct {
	// CustomerID nil or "" means no customer.
	CustomerID    *string
	ReferenceText string
	// QuoteDate nil keeps the quote's date (today for a new one).
	QuoteDate           *time.Time
	ValidUntil          *time.Time
	PricesIncludeTax    bool
	DiscountBasisPoints int
	CurrencyCode        string
	Lines               []Line
	LayoutID            *string
}

func NewQuote(tenantID string, in Input, createdBy string, now time.Time) (*Quote, error) {
	q := &Quote{TenantID: tenantID, CreatedBy: createdBy, CreatedAt: now}
	if err := q.Revise(in, now); err != nil {
		return nil, err
	}
	return q, nil
}

// Revise replaces the quote's content; on an invalid input the quote is
// left as it was.
func (q *Quote) Revise(in Input, now time.Time) error {
	if q.Answer != "" {
		return ErrQuoteAnswered
	}
	ref := strings.TrimSpace(in.ReferenceText)
	date := q.QuoteDate
	if in.QuoteDate != nil {
		date = dateOf(*in.QuoteDate)
	} else if date.IsZero() {
		date = dateOf(now)
	}
	var until *time.Time
	if in.ValidUntil != nil {
		u := dateOf(*in.ValidUntil)
		until = &u
	}
	if err := validate(ref, in); err != nil {
		return err
	}
	if until != nil && until.Before(date) {
		return ErrExpiresBeforeDate
	}
	q.ReferenceText, q.QuoteDate, q.ValidUntil, q.PricesIncludeTax = ref, date, until, in.PricesIncludeTax
	q.Customer = reviseCustomer(q.Customer, in.CustomerID)
	q.DiscountBasisPoints = in.DiscountBasisPoints
	q.CurrencyCode = in.CurrencyCode
	q.LayoutID = nonEmptyID(in.LayoutID)
	q.Lines = make([]Line, len(in.Lines))
	for i, l := range in.Lines {
		l.Description = strings.TrimSpace(l.Description)
		q.Lines[i] = l
	}
	q.UpdatedAt = now
	return nil
}

func validate(ref string, in Input) error {
	switch {
	case utf8.RuneCountInString(ref) > maxReferenceLength:
		return ErrReferenceTooLong
	case in.DiscountBasisPoints < 0 || in.DiscountBasisPoints > fullDiscount:
		return ErrInvalidDiscount
	case (in.CurrencyCode != "" || len(in.Lines) > 0) && !currencyCode.MatchString(in.CurrencyCode):
		return ErrInvalidCurrency
	case len(in.Lines) > MaxLines:
		return ErrTooManyLines
	}
	seen := make(map[string]bool, len(in.Lines))
	for _, l := range in.Lines {
		if l.Quantity < 0 || l.UnitPriceMinorUnits < 0 {
			return ErrInvalidLine
		}
		if l.IsFree() {
			switch {
			case strings.TrimSpace(l.Description) == "":
				return ErrFreeLineNeedsDescription
			case l.VATCodeID == nil || *l.VATCodeID == "":
				return ErrFreeLineNeedsVAT
			}
			continue
		}
		if l.ProductID == "" {
			return ErrInvalidLine
		}
		if seen[l.SKUID] {
			return ErrDuplicateLine
		}
		seen[l.SKUID] = true
	}
	return nil
}

func reviseCustomer(current *CustomerRef, id *string) *CustomerRef {
	if id == nil || *id == "" {
		return nil
	}
	if current != nil && current.ID == *id {
		return current
	}
	return &CustomerRef{ID: *id}
}

// IsDraft reports a quote still being written: it has no number yet,
// and is saved as it is edited.
func (q Quote) IsDraft() bool { return q.Number == 0 }

// CanFinalise checks the draft can be made final: it has a line.
func (q Quote) CanFinalise() error {
	switch {
	case !q.IsDraft():
		return ErrAlreadyFinal
	case len(q.Lines) == 0:
		return ErrEmptyQuote
	}
	return nil
}

// Finalise makes the draft final under its number.
func (q *Quote) Finalise(number int64, now time.Time) error {
	if err := q.CanFinalise(); err != nil {
		return err
	}
	q.Number, q.UpdatedAt = number, now
	return nil
}

// CustomerID is the quote's customer id, nil when it has none.
func (q Quote) CustomerID() *string {
	if q.Customer == nil {
		return nil
	}
	id := q.Customer.ID
	return &id
}

// Total is the sum of every line's quantity times its price.
func (q Quote) Total() int64 {
	var total int64
	for _, l := range q.Lines {
		total += l.Quantity * l.UnitPriceMinorUnits
	}
	return total
}

// Reference is how a quote number is shown: Q-0007.
func Reference(number int64) string {
	return fmt.Sprintf("Q-%04d", number)
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func nonEmptyID(id *string) *string {
	if id == nil || *id == "" {
		return nil
	}
	v := *id
	return &v
}
