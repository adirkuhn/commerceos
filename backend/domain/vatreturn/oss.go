package vatreturn

import (
	"context"
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrOSSNotOver: an OSS return is filed once its quarter has ended.
	ErrOSSNotOver = errs.New("OSS_RETURN_NOT_OVER", "an OSS return can be filed once its quarter has ended")
	// ErrOSSFiled: the quarter's OSS return was filed before.
	ErrOSSFiled = errs.New("OSS_RETURN_ALREADY_FILED", "the OSS return of this quarter has been filed")
	// ErrInvalidQuarter: a quarter starts on 1 January, April, July or
	// October.
	ErrInvalidQuarter = errs.New("OSS_INVALID_QUARTER", "an OSS quarter starts on the first day of January, April, July or October")
)

// OSSThresholdMinor is the yearly EU-wide threshold (EUR 10,000) of
// distance sales to consumers in other EU countries above which their VAT
// is charged at the customer's country's rate.
const OSSThresholdMinor int64 = 1_000_000

// OSSNearPercent: the threshold warns from this share on.
const OSSNearPercent = 80

// ThresholdStatus is how far the year's EU distance sales are from the
// threshold.
type ThresholdStatus string

const (
	ThresholdBelow ThresholdStatus = "below"
	ThresholdNear  ThresholdStatus = "near"
	ThresholdOver  ThresholdStatus = "over"
)

// Threshold is the year's EU distance sales against the threshold.
type Threshold struct {
	Year       int
	SalesMinor int64
	Status     ThresholdStatus
}

// ThresholdOf rates sales against the threshold.
func ThresholdOf(year int, sales int64) Threshold {
	t := Threshold{Year: year, SalesMinor: sales, Status: ThresholdBelow}
	switch {
	case sales > OSSThresholdMinor:
		t.Status = ThresholdOver
	case sales*100 >= OSSThresholdMinor*OSSNearPercent:
		t.Status = ThresholdNear
	}
	return t
}

// OSSActive says whether sales to consumers in other EU countries are
// charged at their country's rate: when the shop is registered for OSS,
// or once the threshold is passed (in the year or the year before).
func OSSActive(registered bool, this, last Threshold) bool {
	return registered || this.Status == ThresholdOver || last.Status == ThresholdOver
}

// OSSRow is the sum of an OSS code's journal lines on one side, debit
// positive.
type OSSRow struct {
	Country         string
	RateBasisPoints int
	Side            Side
	AmountMinor     int64
}

// OSSLine is one country and rate of the OSS return, in minor units
// (the OSS return is in euros and cents).
type OSSLine struct {
	Country         string `json:"country"`
	RateBasisPoints int    `json:"rate_basis_points"`
	BaseMinor       int64  `json:"base_minor"`
	VATMinor        int64  `json:"vat_minor"`
}

// OSS adds the rows up per country and rate, credit positive.
func OSS(rows []OSSRow) []OSSLine {
	type key struct {
		country string
		rate    int
	}
	at := map[key]*OSSLine{}
	for _, r := range rows {
		k := key{r.Country, r.RateBasisPoints}
		l, ok := at[k]
		if !ok {
			l = &OSSLine{Country: r.Country, RateBasisPoints: r.RateBasisPoints}
			at[k] = l
		}
		switch r.Side {
		case Base:
			l.BaseMinor -= r.AmountMinor
		case Payable:
			l.VATMinor -= r.AmountMinor
		}
	}
	out := make([]OSSLine, 0, len(at))
	for _, l := range at {
		if l.BaseMinor != 0 || l.VATMinor != 0 {
			out = append(out, *l)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Country != out[j].Country {
			return out[i].Country < out[j].Country
		}
		return out[i].RateBasisPoints > out[j].RateBasisPoints
	})
	return out
}

// Quarter is the quarter a day falls in.
func Quarter(d time.Time) (start, end time.Time) {
	m := (int(d.Month())-1)/3*3 + 1
	start = time.Date(d.Year(), time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 3, -1)
}

// ParseQuarter checks that start is a quarter's first day.
func ParseQuarter(start time.Time) (time.Time, time.Time, error) {
	s, e := Quarter(start)
	if !s.Equal(time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)) {
		return time.Time{}, time.Time{}, ErrInvalidQuarter
	}
	return s, e, nil
}

// OSSFiling is a filed OSS return.
type OSSFiling struct {
	Start   time.Time
	End     time.Time
	FiledAt time.Time
	FiledBy string
	Lines   []OSSLine
}

// OSSStore reads the journal for the OSS return and keeps filings; it runs
// in the caller's tenant transaction.
type OSSStore interface {
	OSSRows(ctx context.Context, from, to time.Time) ([]OSSRow, error)
	// DistanceSales is the turnover invoiced from through to to consumers
	// (no VAT number) in EU countries other than home.
	DistanceSales(ctx context.Context, home string, eu []string, from, to time.Time) (int64, error)
	OSSFilings(ctx context.Context) ([]OSSFiling, error)
	FileOSS(ctx context.Context, f OSSFiling) error
	OSSRegistered(ctx context.Context) (bool, error)
	SetOSSRegistered(ctx context.Context, on bool) error
}
