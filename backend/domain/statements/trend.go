package statements

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// Grain is how a trend splits its period: per month or per quarter.
type Grain string

const (
	Month   Grain = "month"
	Quarter Grain = "quarter"
)

// MaxBuckets is the most columns a trend has: two years of months.
const MaxBuckets = 24

var (
	ErrUnknownGrain = errs.New("REPORT_UNKNOWN_GRAIN", "a trend is per month or per quarter")
	ErrTooLong      = errs.New("REPORT_RANGE_TOO_LONG", "a trend has at most 24 columns; pick a shorter period or quarters")
	ErrRangeOrder   = errs.New("REPORT_RANGE_INVALID", "a report's start date must not be after its end date")
)

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// SplitRange splits r into whole months or quarters; the first and last are
// cut to r.
func SplitRange(r Range, g Grain) ([]Range, error) {
	step := 0
	switch g {
	case Month:
		step = 1
	case Quarter:
		step = 3
	default:
		return nil, ErrUnknownGrain
	}
	if r.From.After(r.To) {
		return nil, ErrRangeOrder
	}
	start := monthStart(r.From)
	if g == Quarter {
		start = time.Date(start.Year(), time.Month((int(start.Month())-1)/3*3+1), 1, 0, 0, 0, 0, time.UTC)
	}
	var out []Range
	for s := start; !s.After(r.To); s = s.AddDate(0, step, 0) {
		if len(out) == MaxBuckets {
			return nil, ErrTooLong
		}
		b := Range{From: s, To: s.AddDate(0, step, -1)}
		if b.From.Before(r.From) {
			b.From = r.From
		}
		if b.To.After(r.To) {
			b.To = r.To
		}
		out = append(out, b)
	}
	return out, nil
}

// yearEarlier is the same day a year before; the 29th of February becomes
// the 28th.
func yearEarlier(t time.Time) time.Time {
	y, m, d := t.Date()
	last := time.Date(y-1, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if d > last {
		d = last
	}
	return time.Date(y-1, m, d, 0, 0, 0, 0, time.UTC)
}

// YearEarlier is each range a year before, to compare with.
func YearEarlier(rs []Range) []Range {
	out := make([]Range, len(rs))
	for i, r := range rs {
		out[i] = Range{From: yearEarlier(r.From), To: yearEarlier(r.To)}
	}
	return out
}

// Trend is revenue and costs per account over a period's months or
// quarters, optionally next to the same months a year before. Its
// profit-and-loss columns are the buckets first, then the compared ones.
type Trend struct {
	Grain   Grain
	Buckets []Range
	Compare []Range
	ProfitAndLoss
}

// NewTrend lays out each column's movements (one per bucket, then one per
// compared bucket) as a profit and loss account.
func NewTrend(g Grain, buckets, compare []Range, chart []ledger.Account, headings Headings, columns ...[]journal.Balance) Trend {
	all := append(append([]Range(nil), buckets...), compare...)
	return Trend{Grain: g, Buckets: buckets, Compare: compare, ProfitAndLoss: NewProfitAndLoss(all, chart, headings, columns...)}
}
