package statements

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// MaxColumns is the most columns a balance sheet or profit and loss
// account has: a year by month next to the year before, with totals.
const MaxColumns = 30

var (
	ErrNoColumns      = errs.New("REPORT_NO_COLUMNS", "a report needs at least one date or period")
	ErrTooManyColumns = errs.New("REPORT_TOO_MANY_COLUMNS", "a report has at most 30 columns")
	ErrRangesUnpaired = errs.New("REPORT_RANGES_UNPAIRED", "every period needs a start and an end")
)

// CheckColumns says whether a report may have n columns.
func CheckColumns(n int) error {
	switch {
	case n == 0:
		return ErrNoColumns
	case n > MaxColumns:
		return ErrTooManyColumns
	}
	return nil
}

// PairRanges makes the periods of a report's columns from their starts
// and ends, the n-th start with the n-th end.
func PairRanges(froms, tos []time.Time) ([]Range, error) {
	if len(froms) != len(tos) {
		return nil, ErrRangesUnpaired
	}
	if err := CheckColumns(len(froms)); err != nil {
		return nil, err
	}
	out := make([]Range, len(froms))
	for i := range froms {
		if froms[i].After(tos[i]) {
			return nil, ErrRangeOrder
		}
		out[i] = Range{From: froms[i], To: tos[i]}
	}
	return out, nil
}
