// Package vat holds a shop's VAT codes: the rates documents pick per line,
// each reporting to boxes of the country's VAT return.
package vat

import (
	"context"
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNameRequired = errs.New("VAT_CODE_NAME_REQUIRED", "a VAT code needs a name")
	ErrInvalidKind  = errs.New("VAT_CODE_INVALID_KIND", "a VAT code is for sales, purchases or journal entries")
	ErrInvalidRate  = errs.New("VAT_CODE_INVALID_RATE", "a VAT rate is 0 to 100%")
	// ErrUnsupportedCountry: no VAT codes are known for the country yet.
	ErrUnsupportedCountry = errs.New("VAT_CODE_UNSUPPORTED_COUNTRY", "VAT codes for this country are not available yet")
	// ErrCodeNotFound: no such (OSS) code.
	ErrCodeNotFound = errs.New("VAT_CODE_NOT_FOUND", "VAT code not found")
	// ErrRevenueNotSales: only a sales code books turnover.
	ErrRevenueNotSales = errs.New("VAT_CODE_REVENUE_NOT_SALES", "only a sales VAT code has a revenue account")
	// ErrRevenueAccount: the account picked is not a revenue account of
	// the shop's chart.
	ErrRevenueAccount = errs.New("VAT_CODE_REVENUE_ACCOUNT", "a VAT code's revenue account is one of the shop's revenue accounts")
	// ErrNoCodeForSalesLine: an order line charged a rate none of the
	// shop's active sales codes has (or charged nothing and there is no
	// default), so it was saved without a VAT code.
	ErrNoCodeForSalesLine = errs.New("VAT_CODE_NONE_FOR_SALES_LINE", "an order line has no VAT code at the rate it charged")
)

// Kind is the documents a code is for.
type Kind string

const (
	Sales    Kind = "sales"
	Purchase Kind = "purchase"
	Journal  Kind = "journal"
)

func (k Kind) Valid() bool { return k == Sales || k == Purchase || k == Journal }

// Code is one VAT code of a shop.
type Code struct {
	ID       string
	TenantID string
	// Key names a seeded code ("sales_high"); empty for one the shop added.
	Key  string
	Name string
	Kind Kind
	// RateBasisPoints: 2100 is 21%.
	RateBasisPoints int
	// Boxes of the VAT return the code reports to, such as "1a".
	Boxes    []string
	Active   bool
	Position int
	// IsDefault marks the sales code a product without its own is sold at;
	// one per shop.
	IsDefault bool
	// Country is set on an OSS code: the EU country whose VAT it charges
	// a consumer there (one-stop shop). Empty for the shop's own codes.
	Country string
	// RevenueAccountID is the ledger account a sales line at this code
	// books its turnover on when the line has no category of its own; nil
	// books it on the sales account.
	RevenueAccountID *string
}

// TurnoverBox is the box of the VAT return a sales code's turnover is
// reported in: its first box, or 3c for an OSS code (a distance sale to a
// consumer elsewhere in the EU). "" for any other code.
func (c Code) TurnoverBox() string {
	if c.Kind != Sales {
		return ""
	}
	if c.Country != "" {
		return "3c"
	}
	if len(c.Boxes) > 0 {
		return c.Boxes[0]
	}
	return ""
}

// zeroRatedOnPurpose are the seeded sales codes that charge no VAT for a
// reason the law gives: a supply abroad (export, intra-EU reverse
// charge), the buyer paying it (domestic reverse charge), or an exempt
// supply. The plain "0%" code (sales_zero) is not among them: it is also
// what a line falls back to when its channel charged nothing.
var zeroRatedOnPurpose = map[string]bool{
	"sales_export": true, "sales_eu": true, "sales_eu_services": true, "sales_reverse": true, "sales_exempt": true,
}

// ZeroRatedOnPurpose says the code is a sales code at 0% for a reason
// (export, reverse charge, exempt), so a line at it was meant to carry no
// VAT. A code the shop added itself has no such kind and says nothing
// about why it is 0%.
func (c Code) ZeroRatedOnPurpose() bool {
	return c.Kind == Sales && c.RateBasisPoints == 0 && zeroRatedOnPurpose[c.Key]
}

// Validate checks what every code must satisfy.
func (c Code) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return ErrNameRequired
	}
	if !c.Kind.Valid() {
		return ErrInvalidKind
	}
	if c.RateBasisPoints < 0 || c.RateBasisPoints > 10000 {
		return ErrInvalidRate
	}
	return nil
}

// CheckRevenueAccount says whether code can book its turnover on
// accountID (nil: on the sales account); revenue are the ids of the
// chart's revenue accounts.
func CheckRevenueAccount(code Code, accountID *string, revenue map[string]bool) error {
	if accountID == nil {
		return nil
	}
	if code.Kind != Sales {
		return ErrRevenueNotSales
	}
	if !revenue[*accountID] {
		return ErrRevenueAccount
	}
	return nil
}

// NewSalesCode is a sales code the shop adds itself (no seeded key, no VAT
// return box), placed after its existing codes.
func NewSalesCode(tenantID, name string, rateBasisPoints int, existing []Code) (Code, error) {
	position := 0
	for _, c := range existing {
		if c.Position >= position {
			position = c.Position + 1
		}
	}
	c := Code{TenantID: tenantID, Name: strings.TrimSpace(name), Kind: Sales, RateBasisPoints: rateBasisPoints,
		Boxes: []string{}, Active: true, Position: position}
	if err := c.Validate(); err != nil {
		return Code{}, err
	}
	return c, nil
}

// Repository stores a shop's codes, scoped to the tenant in ctx by RLS.
type Repository interface {
	List(ctx context.Context) ([]Code, error)
	CreateAll(ctx context.Context, codes []Code) error
}

// RateOf is the rate a product line is sold at: its own code, or the
// shop's default sales code when it has none. ok is false when neither is
// found.
func RateOf(codes []Code, id *string) (rate int, ok bool) {
	for _, c := range codes {
		if (id != nil && c.ID == *id) || (id == nil && c.IsDefault) {
			return c.RateBasisPoints, true
		}
	}
	return 0, false
}
