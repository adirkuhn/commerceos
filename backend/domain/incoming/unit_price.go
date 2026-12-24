package incoming

import (
	"strconv"
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// UnitPriceDecimals is how many decimals a line's unit price may have.
const UnitPriceDecimals = 4

var (
	ErrUnitPriceTooPrecise = errs.New("INCOMING_UNIT_PRICE_TOO_PRECISE", "a unit price has at most 4 decimals")
	ErrUnitPriceInvalid    = errs.New("INCOMING_UNIT_PRICE_INVALID", "a unit price is a number such as 1.879")
)

// maxUnitPriceDigits bounds the whole part of a typed price, so that the
// price in ten-thousandths times a quantity stays far inside int64.
const maxUnitPriceDigits = 10

// UnitPriceE4 is the exact unit price in ten-thousandths of the currency
// (1.879 is 18790).
func (l Line) UnitPriceE4() int64 { return l.UnitPriceMinor*100 + l.UnitPriceFractionE4 }

// SetUnitPriceE4 sets the exact unit price, in ten-thousandths: the cents
// rounded half away from zero, and what is left below them.
func (l *Line) SetUnitPriceE4(e4 int64) {
	l.UnitPriceMinor = roundDiv(e4, 100)
	l.UnitPriceFractionE4 = e4 - l.UnitPriceMinor*100
}

// UnitPrice is the exact unit price as a decimal with 2 to 4 decimals, as
// many as it has: "1.879", "1.88", "10.00".
func (l Line) UnitPrice() string { return DecimalE4(l.UnitPriceE4()) }

// DecimalE4 writes an amount in ten-thousandths of the currency with 2 to
// 4 decimals, as many as it has: 18790 is "1.879".
func DecimalE4(e4 int64) string {
	sign := ""
	if e4 < 0 {
		sign, e4 = "-", -e4
	}
	frac := strings.TrimRight(strconv.FormatInt(10000+e4%10000, 10)[1:], "0")
	for len(frac) < 2 {
		frac += "0"
	}
	return sign + strconv.FormatInt(e4/10000, 10) + "." + frac
}

// ParseUnitPrice reads a unit price written with a dot and up to 4
// decimals ("1.879", "-0.05", "10") into ten-thousandths of the currency.
// More decimals are ErrUnitPriceTooPrecise; anything else not such a
// number is ErrUnitPriceInvalid.
func ParseUnitPrice(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, hasDot := strings.Cut(s, ".")
	if !digits(whole) || len(whole) > maxUnitPriceDigits || hasDot && !digits(frac) {
		return 0, ErrUnitPriceInvalid
	}
	if len(frac) > UnitPriceDecimals {
		return 0, ErrUnitPriceTooPrecise
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, ErrUnitPriceInvalid
	}
	f, _ := strconv.ParseInt((frac + "0000")[:UnitPriceDecimals], 10, 64)
	e4 := w*10000 + f
	if neg {
		e4 = -e4
	}
	return e4, nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
