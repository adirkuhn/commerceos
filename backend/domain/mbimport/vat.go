package mbimport

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/adirkuhn/commerceos/domain/vat"
)

// RateClass is what a Moneybird tax rate is for, read from its name:
// Moneybird keeps no field for it, and a shop names its rates after it
// ("Btw verlegd", "Export buiten de EU").
type RateClass string

const (
	// ClassPlain is VAT charged at the rate, at home.
	ClassPlain RateClass = "plain"
	// ClassReverse is VAT reverse-charged at home ("btw verlegd").
	ClassReverse RateClass = "reverse"
	// ClassEU is goods to or from another EU country (ICP).
	ClassEU RateClass = "eu"
	// ClassEUServices is services to or from another EU country.
	ClassEUServices RateClass = "eu_services"
	// ClassOutsideEU is export, or import from outside the EU.
	ClassOutsideEU RateClass = "outside_eu"
	ClassExempt    RateClass = "exempt"
	// ClassNone is outside VAT altogether ("geen btw").
	ClassNone RateClass = "none"
)

var (
	euWord       = regexp.MustCompile(`\beu\b|\beuropese unie\b|\beuropean union\b`)
	icpWord      = regexp.MustCompile(`intracommunaut|intra-communit|\bicp\b|\bicl\b`)
	outsideWords = []string{"buiten de eu", "buiten eu", "outside the eu", "outside eu", "non-eu", "export", "uitvoer", "invoer", "import"}
	serviceWords = []string{"dienst", "service"}
	reverseWords = []string{"verlegd", "reverse"}
	exemptWords  = []string{"vrijgesteld", "exempt"}
	noneWords    = []string{"geen btw", "no vat", "zonder btw", "niet belast", "not taxed", "buiten de btw", "outside the scope"}
)

func hasAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// ClassOf reads what a rate is for from its name, in Dutch or English.
func ClassOf(name string) RateClass {
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case hasAny(n, outsideWords):
		return ClassOutsideEU
	case euWord.MatchString(n) || icpWord.MatchString(n):
		if hasAny(n, serviceWords) {
			return ClassEUServices
		}
		return ClassEU
	case hasAny(n, reverseWords):
		return ClassReverse
	case hasAny(n, exemptWords):
		return ClassExempt
	case hasAny(n, noneWords):
		return ClassNone
	}
	return ClassPlain
}

// seededKey is the key of the Dutch seeded code (domain/vat) that a
// domestic rate of this kind, class and rate is; "" when none is.
func seededKey(kind vat.Kind, class RateClass, bp int) string {
	switch kind {
	case vat.Sales:
		switch class {
		case ClassPlain:
			return map[int]string{2100: "sales_high", 900: "sales_low", 0: "sales_zero"}[bp]
		case ClassReverse:
			return "sales_reverse"
		case ClassEU:
			return "sales_eu"
		case ClassEUServices:
			return "sales_eu_services"
		case ClassOutsideEU:
			return "sales_export"
		case ClassExempt, ClassNone:
			return "sales_exempt"
		}
	case vat.Purchase:
		switch class {
		case ClassPlain:
			return map[int]string{2100: "purchase_high", 900: "purchase_low", 0: "purchase_none"}[bp]
		case ClassExempt, ClassNone:
			return "purchase_none"
		case ClassReverse:
			return map[int]string{2100: "purchase_reverse_high", 900: "purchase_reverse_low"}[bp]
		case ClassEU, ClassEUServices:
			return map[int]string{2100: "purchase_eu_high", 900: "purchase_eu_low"}[bp]
		case ClassOutsideEU:
			return map[int]string{2100: "purchase_import_high"}[bp]
		}
	case vat.Journal:
		if class == ClassPlain && bp == 2100 {
			return "journal_private_use"
		}
	}
	return ""
}

// foreign is the EU country a rate charges a consumer's VAT of (OSS); ""
// for the shop's own country or none.
func foreign(r TaxRate, home string) string {
	c := strings.ToUpper(Text(r.Country))
	if strings.EqualFold(c, home) {
		return ""
	}
	return c
}

// MatchVATCode finds the shop's VAT code for a Moneybird tax rate: of the
// same kind (sales, purchase, journal), rate and country. At home the
// seeded code of the rate's class wins (21% to "sales_high", "Btw
// verlegd" to "sales_reverse"), then a code with the rate's name. Only
// when several codes are still left is the first by position taken and
// ambiguous true. ok is false when the shop has no code for the rate.
func MatchVATCode(codes []vat.Code, r TaxRate, home string) (id string, ambiguous, ok bool) {
	bp, err := BasisPoints(r.Percentage)
	if err != nil {
		return "", false, false
	}
	kind, country := VATKind(r.TaxRateType), foreign(r, home)
	if country == "" {
		if key := seededKey(kind, ClassOf(r.Name), bp); key != "" {
			for _, c := range codes {
				if c.Key == key && c.Active && c.Kind == kind && c.RateBasisPoints == bp && c.Country == "" {
					return c.ID, false, true
				}
			}
		}
	}
	fits := func(active bool) []vat.Code {
		var out []vat.Code
		for _, c := range codes {
			if c.Active == active && c.Kind == kind && c.RateBasisPoints == bp && strings.EqualFold(c.Country, country) {
				out = append(out, c)
			}
		}
		return out
	}
	found := fits(true)
	if len(found) == 0 {
		found = fits(false)
	}
	if len(found) == 0 {
		return "", false, false
	}
	if len(found) == 1 {
		return found[0].ID, false, true
	}
	name := strings.TrimSpace(r.Name)
	for _, c := range found {
		if name != "" && strings.EqualFold(strings.TrimSpace(c.Name), name) {
			return c.ID, false, true
		}
	}
	best := found[0]
	for _, c := range found[1:] {
		if c.Position < best.Position {
			best = c
		}
	}
	return best.ID, true, true
}

// MissingCode is the VAT code to add for a Moneybird rate the shop has no
// code for: its name, kind, rate, country, and the boxes of the Dutch
// return its class reports to. It is active, as document lines take only
// active codes. ok is false when the rate cannot be read.
func MissingCode(r TaxRate, home string) (vat.Code, bool) {
	bp, err := BasisPoints(r.Percentage)
	if err != nil || bp < 0 || bp > 10000 {
		return vat.Code{}, false
	}
	kind, country := VATKind(r.TaxRateType), foreign(r, home)
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = percent(bp) + " (Moneybird)"
	}
	boxes := []string{}
	if country == "" {
		boxes = boxesFor(kind, ClassOf(r.Name), bp)
	}
	return vat.Code{Name: name, Kind: kind, RateBasisPoints: bp, Boxes: boxes, Active: true, Country: country}, true
}

func boxesFor(kind vat.Kind, class RateClass, bp int) []string {
	switch kind {
	case vat.Sales:
		switch class {
		case ClassPlain:
			switch {
			case bp == 2100:
				return []string{"1a"}
			case bp == 0:
				return []string{"1e"}
			}
			return []string{"1b"}
		case ClassReverse:
			return []string{"1e"}
		case ClassEU, ClassEUServices:
			return []string{"3b"}
		case ClassOutsideEU:
			return []string{"3a"}
		}
	case vat.Purchase:
		switch class {
		case ClassPlain:
			if bp > 0 {
				return []string{"5b"}
			}
		case ClassReverse:
			return []string{"2a", "5b"}
		case ClassEU, ClassEUServices:
			return []string{"4b", "5b"}
		case ClassOutsideEU:
			return []string{"4a", "5b"}
		}
	case vat.Journal:
		if class == ClassPlain && bp > 0 {
			return []string{"1d"}
		}
	}
	return []string{}
}

// percent writes basis points as a percentage: 2100 "21%", 950 "9.5%".
func percent(bp int) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%02d", bp/100, bp%100), "0"), ".") + "%"
}

// DescribeRate names a Moneybird rate for the owner: its percentage, name
// and what it is used on.
func DescribeRate(r TaxRate) string {
	pct := string(r.Percentage)
	if bp, err := BasisPoints(r.Percentage); err == nil {
		pct = percent(bp)
	}
	use := "sales"
	switch VATKind(r.TaxRateType) {
	case vat.Purchase:
		use = "purchases"
	case vat.Journal:
		use = "journal"
	}
	return fmt.Sprintf("%s %q, %s", pct, strings.TrimSpace(r.Name), use)
}
