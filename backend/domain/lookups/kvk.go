package lookups

import (
	"context"
	"strings"
	"unicode/utf8"
)

// KVKQuery is a search of the KVK register: by KVK number or by name.
type KVKQuery struct {
	KVKNumber string
	Name      string
}

// ParseKVKQuery reads what someone typed: 8 digits (spaces allowed) is a
// KVK number, anything else of 2-100 characters a name.
func ParseKVKQuery(s string) (KVKQuery, error) {
	s = strings.Join(strings.Fields(s), " ")
	if digits := strings.ReplaceAll(s, " ", ""); CheckKVKNumber(digits) == nil {
		return KVKQuery{KVKNumber: digits}, nil
	}
	if n := utf8.RuneCountInString(s); n < 2 || n > 100 {
		return KVKQuery{}, ErrKVKQueryInvalid
	}
	return KVKQuery{Name: s}, nil
}

func allDigits(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// CheckKVKNumber says whether s is a KVK number: 8 digits.
func CheckKVKNumber(s string) error {
	if !allDigits(s, 8) {
		return ErrKVKNumberInvalid
	}
	return nil
}

// CheckEstablishmentNumber says whether s is empty or an establishment
// number (vestigingsnummer): 12 digits.
func CheckEstablishmentNumber(s string) error {
	if s != "" && !allDigits(s, 12) {
		return ErrKVKNumberInvalid
	}
	return nil
}

// KVKAddress is a Dutch (or foreign) address as KVK registers it.
type KVKAddress struct {
	Street      string
	HouseNumber string
	HouseLetter string
	Addition    string
	PostalCode  string
	City        string
	// Country is an ISO 3166-1 alpha-2 code; NL for a Dutch address.
	Country string
}

// FullHouseNumber is the house number with its letter and addition, as
// written in an address: 12a-2.
func (a KVKAddress) FullHouseNumber() string {
	n := a.HouseNumber + a.HouseLetter
	if a.Addition != "" && n != "" {
		n += "-" + a.Addition
	}
	return n
}

// KVKResult is one search result: a business, or one of its
// establishments.
type KVKResult struct {
	KVKNumber           string
	EstablishmentNumber string
	Name                string
	Street              string
	City                string
	// Main says whether this is the business's main establishment.
	Main bool
}

// KVKProfile is what fills a form from a picked result.
type KVKProfile struct {
	KVKNumber           string
	EstablishmentNumber string
	Name                string
	TradeNames          []string
	LegalForm           string
	Address             KVKAddress
}

// KVKAccess is a shop's way into the KVK API.
type KVKAccess struct {
	Key         string
	Environment KVKEnvironment
}

// KVK searches the KVK register. Errors: ErrKVKKeyRejected,
// ErrKVKRateLimited, ErrKVKNotFound (profile only), ErrKVKUnavailable.
type KVK interface {
	Search(ctx context.Context, a KVKAccess, q KVKQuery) ([]KVKResult, error)
	// Profile is a business's profile; with an establishment number,
	// that establishment's address instead of the main one's.
	Profile(ctx context.Context, a KVKAccess, kvkNumber, establishment string) (*KVKProfile, error)
}

// KVKWebsite searches the KVK register through the public search of the
// KVK website: no key, experimental and unofficial. Errors:
// ErrKVKBlocked, ErrKVKRateLimited, ErrKVKNotFound (profile only),
// ErrKVKUnavailable.
type KVKWebsite interface {
	Search(ctx context.Context, q KVKQuery) ([]KVKResult, error)
	// Profile is what the search shows of a business: no trade names,
	// and the address of the establishment asked for or else the main one.
	Profile(ctx context.Context, kvkNumber, establishment string) (*KVKProfile, error)
}
