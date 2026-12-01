package workflows

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// StandardNumberFormat numbers invoices 2026-0001, 2026-0002, … and
// starts again each year.
const StandardNumberFormat = "{year}-{number:4}"

// maxNumberFormat bounds a number format's length.
const maxNumberFormat = 40

var ErrInvalidNumberFormat = errs.New("WORKFLOW_INVALID_NUMBER_FORMAT",
	"a number format has {number} (or {number:4} for at least four digits) once, at most one {year}, and otherwise only letters, digits and - / . _ (at most 40 characters)")

// NumberFormat is how a workflow numbers its invoices: letters, digits
// and - / . _ as they are, {year} for the invoice's year, and {number} for
// its place in the series, {number:n} padded with zeros to n digits. Each
// format is its own series; one with a {year} starts again every year.
type NumberFormat string

var (
	formatToken   = regexp.MustCompile(`\{[^{}]*\}`)
	numberToken   = regexp.MustCompile(`^\{number(?::([1-9]))?\}$`)
	formatLiteral = regexp.MustCompile(`^[A-Za-z0-9/._-]*$`)
)

// Check reports whether f is a format invoices can be numbered by.
func (f NumberFormat) Check() error {
	s := string(f)
	if s == "" || len(s) > maxNumberFormat {
		return ErrInvalidNumberFormat
	}
	numbers, years := 0, 0
	for _, tok := range formatToken.FindAllString(s, -1) {
		switch {
		case tok == "{year}":
			years++
		case numberToken.MatchString(tok):
			numbers++
		default:
			return ErrInvalidNumberFormat
		}
	}
	if numbers != 1 || years > 1 || !formatLiteral.MatchString(formatToken.ReplaceAllString(s, "")) {
		return ErrInvalidNumberFormat
	}
	return nil
}

// Yearly reports whether the series starts again each year.
func (f NumberFormat) Yearly() bool { return strings.Contains(string(f), "{year}") }

// SeriesYear is the year whose series an invoice of year counts in: year
// itself for a yearly series, 0 for one that runs on.
func (f NumberFormat) SeriesYear(year int) int {
	if f.Yearly() {
		return year
	}
	return 0
}

// Number is the seq-th invoice number of year's series. f must pass
// Check.
func (f NumberFormat) Number(year, seq int) string {
	return formatToken.ReplaceAllStringFunc(string(f), func(tok string) string {
		if tok == "{year}" {
			return strconv.Itoa(year)
		}
		width := 0
		if m := numberToken.FindStringSubmatch(tok); m != nil && m[1] != "" {
			width, _ = strconv.Atoi(m[1])
		}
		return fmt.Sprintf("%0*d", width, seq)
	})
}
