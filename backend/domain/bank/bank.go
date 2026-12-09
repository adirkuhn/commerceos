// Package bank holds the checks on bank details that company profiles,
// customers, suppliers and bank accounts share.
package bank

import (
	"math/big"
	"regexp"
	"strings"
)

var (
	ibanPattern = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	bicPattern  = regexp.MustCompile(`^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
	// IBANs and BICs are commonly written with spaces, dots or dashes.
	separators = strings.NewReplacer(" ", "", ".", "", "-", "")
)

// NormalizeIBAN drops separators and upper-cases ("nl91 abna ..." ->
// "NL91ABNA...").
func NormalizeIBAN(s string) string { return strings.ToUpper(separators.Replace(s)) }

// ValidIBAN checks a normalized IBAN's shape and its ISO 13616 mod-97
// checksum.
func ValidIBAN(iban string) bool {
	if !ibanPattern.MatchString(iban) {
		return false
	}
	rearranged := iban[4:] + iban[:4]
	var digits strings.Builder
	for _, r := range rearranged {
		if r >= 'A' && r <= 'Z' {
			digits.WriteString(big.NewInt(int64(r - 'A' + 10)).String())
		} else {
			digits.WriteRune(r)
		}
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

// NormalizeBIC drops separators and upper-cases.
func NormalizeBIC(s string) string { return strings.ToUpper(separators.Replace(s)) }

// ValidBIC checks a normalized BIC: 8 or 11 letters and digits, the
// first six letters.
func ValidBIC(bic string) bool { return bicPattern.MatchString(bic) }
