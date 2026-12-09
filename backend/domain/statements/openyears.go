package statements

import (
	"fmt"
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/journal"
)

// OpenYear is the result of one year not closed into equity yet, per
// column, a profit as positive.
type OpenYear struct {
	Label      string
	Start, End time.Time
	Amounts    []int64
}

// OpenYears turns each year's result into the credit side's view,
// newest year first; a year at zero on every date (closed, or nothing
// booked) is left out.
func OpenYears(years []journal.YearResult) []OpenYear {
	var out []OpenYear
	for _, y := range years {
		amounts := make([]int64, len(y.Amounts))
		open := false
		for i, v := range y.Amounts {
			amounts[i] = -v
			open = open || v != 0
		}
		if open {
			out = append(out, OpenYear{Label: yearLabel(y.Start, y.End), Start: y.Start, End: y.End, Amounts: amounts})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out
}

// yearLabel is "2026" for a year within one calendar year, "2025/2026"
// for one across two.
func yearLabel(start, end time.Time) string {
	if start.Year() == end.Year() {
		return fmt.Sprint(start.Year())
	}
	return fmt.Sprintf("%d/%d", start.Year(), end.Year())
}

// SplitResult sets the result not yet closed apart per year.
func (b *BalanceSheet) SplitResult(years []journal.YearResult) {
	b.OpenYears = OpenYears(years)
}
