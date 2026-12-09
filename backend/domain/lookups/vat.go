package lookups

import (
	"context"
	"strings"
	"time"
)

// viesCountries are the codes VIES checks: the EU member states, Greece
// as EL, and XI for Northern Ireland's goods trade.
var viesCountries = map[string]bool{
	"AT": true, "BE": true, "BG": true, "CY": true, "CZ": true, "DE": true, "DK": true, "EE": true, "EL": true,
	"ES": true, "FI": true, "FR": true, "HR": true, "HU": true, "IE": true, "IT": true, "LT": true, "LU": true,
	"LV": true, "MT": true, "NL": true, "PL": true, "PT": true, "RO": true, "SE": true, "SI": true, "SK": true,
	"XI": true,
}

// NormalizeVATNumber is a VAT number in capitals with only its letters
// and digits: the form the EU sales listing keys customers on.
func NormalizeVATNumber(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// VATNumber is an EU VAT number VIES can check.
type VATNumber struct {
	// Number is the whole number as the shop keeps it (NormalizeVATNumber).
	Number string
	// Country is the VIES country code (EL for Greece, also written GR).
	Country string
	// Local is the number without its country code.
	Local string
}

// ParseVATNumber reads an EU VAT number: a country code VIES knows and
// 2-12 letters or digits.
func ParseVATNumber(s string) (VATNumber, error) {
	n := NormalizeVATNumber(s)
	if len(n) < 4 || len(n) > 14 {
		return VATNumber{}, ErrVATNumberInvalid
	}
	country := n[:2]
	if country == "GR" {
		country = "EL"
	}
	if !viesCountries[country] {
		return VATNumber{}, ErrVATNumberInvalid
	}
	return VATNumber{Number: n, Country: country, Local: n[2:]}, nil
}

// VIESAnswer is what VIES says about a number. VIES answers "---" for a
// name or address a country does not share.
type VIESAnswer struct {
	Valid   bool
	Name    string
	Address string
}

// VATCheck is a shop's latest answer from VIES for one VAT number: kept
// per number, so every customer, supplier or sender with it shares it.
// Only answers are kept; "VIES was down" is not.
type VATCheck struct {
	TenantID  string
	VATNumber string
	Valid     bool
	// Name and Address are as VIES registers them, for a valid number
	// whose country shares them.
	Name      string
	Address   string
	CheckedAt time.Time
}

func registered(s string) string {
	s = strings.TrimSpace(s)
	if s == "---" {
		return ""
	}
	return s
}

// NewVATCheck records VIES's answer for v.
func NewVATCheck(tenantID string, v VATNumber, a VIESAnswer, now time.Time) *VATCheck {
	c := &VATCheck{TenantID: tenantID, VATNumber: v.Number, Valid: a.Valid, CheckedAt: now}
	if a.Valid {
		c.Name, c.Address = registered(a.Name), registered(a.Address)
	}
	return c
}

// VIES checks a VAT number with the EU's VIES service. It returns
// ErrVIESUnavailable when VIES or the member state cannot answer.
type VIES interface {
	Check(ctx context.Context, v VATNumber) (VIESAnswer, error)
}

// VATCheckRepository keeps the shop's checks, in the caller's tenant
// transaction.
type VATCheckRepository interface {
	// SaveCheck replaces the number's check.
	SaveCheck(ctx context.Context, c *VATCheck) error
	// GetCheck is a number's check, ErrVATCheckNotFound without one.
	GetCheck(ctx context.Context, number string) (*VATCheck, error)
	// Checks are the checks of numbers, by number; numbers never checked
	// are left out.
	Checks(ctx context.Context, numbers []string) (map[string]VATCheck, error)
}
