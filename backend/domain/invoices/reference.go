package invoices

import (
	"math/big"
	"strconv"
	"strings"
)

// maxRFBody is how long an RF reference's own part (after "RF" and the two
// check digits) can be.
const maxRFBody = 21

// RFReference is an invoice number as an ISO 11649 structured creditor
// reference ("RF" + two check digits + the number's letters and digits).
// Banks check it, so a payment can be matched to its invoice. It reports
// false when the number has no letters or digits, more than 21, or
// characters outside A–Z and 0–9 besides spaces and separators.
func RFReference(number string) (string, bool) {
	var body strings.Builder
	for _, r := range strings.ToUpper(number) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			body.WriteRune(r)
		case r == ' ' || r == '-' || r == '/' || r == '.' || r == '_':
		default:
			return "", false
		}
	}
	b := body.String()
	if b == "" || len(b) > maxRFBody {
		return "", false
	}
	check := 98 - mod97(b+"RF00")
	return "RF" + string(rune('0'+check/10)) + string(rune('0'+check%10)) + b, true // #nosec G115 -- check is 2-98: two digits
}

// ValidRF reports whether ref (spaces allowed) is a well-formed RF
// reference with correct check digits.
func ValidRF(ref string) bool {
	ref = strings.ToUpper(strings.Join(strings.Fields(ref), ""))
	if len(ref) < 5 || len(ref) > 4+maxRFBody || !strings.HasPrefix(ref, "RF") {
		return false
	}
	for _, r := range ref {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return mod97(ref[4:]+ref[:4]) == 1
}

// GroupRF writes an RF reference in groups of four, as printed.
func GroupRF(ref string) string {
	var out strings.Builder
	for i, r := range ref {
		if i > 0 && i%4 == 0 {
			out.WriteByte(' ')
		}
		out.WriteRune(r)
	}
	return out.String()
}

// mod97 is s, letters counting as 10–35, modulo 97.
func mod97(s string) int {
	var digits strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			digits.WriteString(strconv.Itoa(int(r - 'A' + 10)))
		} else {
			digits.WriteRune(r)
		}
	}
	n, _ := new(big.Int).SetString(digits.String(), 10)
	return int(new(big.Int).Mod(n, big.NewInt(97)).Int64())
}

// PaymentReference is what a customer mentions when paying the invoice:
// its RF reference, or its number when that cannot be one. A draft has
// none.
func (i Invoice) PaymentReference() string {
	if i.Number == "" {
		return ""
	}
	if ref, ok := RFReference(i.Number); ok {
		return ref
	}
	return i.Number
}
