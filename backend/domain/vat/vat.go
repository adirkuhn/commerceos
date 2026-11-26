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

// Repository stores a shop's codes, scoped to the tenant in ctx by RLS.
type Repository interface {
	List(ctx context.Context) ([]Code, error)
	CreateAll(ctx context.Context, codes []Code) error
}
