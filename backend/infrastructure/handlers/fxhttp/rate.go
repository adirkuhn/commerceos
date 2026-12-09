// Package fxhttp reads and writes the exchange rate a document keeps, for
// the APIs of documents in another currency than the shop's.
package fxhttp

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/posting"
)

// Rate writes a document's rate as a decimal; nil stays nil.
func Rate(micros *int64) *string {
	if micros == nil {
		return nil
	}
	s := fx.FormatRateMicros(*micros)
	return &s
}

// ParseRate reads a rate typed in ("1.0876"; a comma works too); nil or
// blank is no rate.
func ParseRate(s *string) (*int64, error) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, nil
	}
	micros, err := fx.ParseRateMicros(strings.ReplaceAll(*s, ",", "."))
	if err != nil {
		return nil, err
	}
	return &micros, nil
}

// InShopCurrency is amount turned into the shop's currency at the rate;
// nil without one.
func InShopCurrency(amount int64, micros *int64) *int64 {
	if micros == nil {
		return nil
	}
	v := posting.ToShop(amount, *micros)
	return &v
}
