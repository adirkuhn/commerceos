package incometax

import (
	"strings"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrCorrectionDescription = errs.New("INCOMETAX_CORRECTION_DESCRIPTION", "a correction needs a description of at most 200 characters")
	ErrCorrectionAmount      = errs.New("INCOMETAX_CORRECTION_AMOUNT", "a correction needs an amount other than 0")
	ErrTooManyCorrections    = errs.New("INCOMETAX_TOO_MANY_CORRECTIONS", "a partner's year has at most 20 corrections")
)

// MaxCorrections is how many corrections a partner's year holds.
const MaxCorrections = 20

const maxDescription = 200

// Correction is a fiscal correction (fiscale correctie) on a partner's
// share of the profit: what the tax counts differently from the books,
// such as costs not deductible (positive, it raises the profit) or a
// deduction the books do not hold (negative).
type Correction struct {
	Description string
	AmountMinor int64
}

// CheckCorrections are the corrections as they are kept (descriptions
// trimmed), or why they cannot be.
func CheckCorrections(cs []Correction) ([]Correction, error) {
	if len(cs) > MaxCorrections {
		return nil, ErrTooManyCorrections
	}
	out := make([]Correction, 0, len(cs))
	for _, c := range cs {
		c.Description = strings.TrimSpace(c.Description)
		if c.Description == "" || utf8.RuneCountInString(c.Description) > maxDescription {
			return nil, ErrCorrectionDescription
		}
		if c.AmountMinor == 0 {
			return nil, ErrCorrectionAmount
		}
		out = append(out, c)
	}
	return out, nil
}

// Total is the corrections added up.
func Total(cs []Correction) int64 {
	var t int64
	for _, c := range cs {
		t += c.AmountMinor
	}
	return t
}

// Movements are a partner's equity accounts' movements over a year,
// debit positive, the closing entry left out.
type Movements struct {
	Capital     int64
	Deposits    int64
	Withdrawals int64
}

// Capital is a partner's capital over a year (credit positive): the
// return's "ondernemingsvermogen" at the start and the end.
type Capital struct {
	StartMinor       int64
	ProfitMinor      int64
	DepositsMinor    int64
	WithdrawalsMinor int64
	// OtherMinor is what was booked on the capital account itself.
	OtherMinor int64
	EndMinor   int64
}

// NewCapital is a partner's capital: what they started with, their share
// of the profit, their private deposits less withdrawals, and what was
// booked straight on their capital.
func NewCapital(startMinor, profitMinor int64, m Movements) Capital {
	c := Capital{StartMinor: startMinor, ProfitMinor: profitMinor, DepositsMinor: -m.Deposits, WithdrawalsMinor: m.Withdrawals, OtherMinor: -m.Capital}
	c.EndMinor = c.StartMinor + c.ProfitMinor + c.DepositsMinor - c.WithdrawalsMinor + c.OtherMinor
	return c
}
