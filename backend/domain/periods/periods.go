// Package periods holds a shop's financial years and VAT periods and the
// lock they put on the books: once a year is closed or a VAT return is
// filed, nothing can be posted on or before its last day. A mistake in a
// locked period is corrected by an entry in the first open one.
//
// The lock date is never stored; it is read from the closed years and
// filed VAT periods each time.
package periods

import (
	"context"
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
)

var (
	ErrLocked          = errs.New("PERIOD_LOCKED", "this date is in a closed year or a filed VAT period; post the correction in an open period")
	ErrYearNotFound    = errs.New("FINANCIAL_YEAR_NOT_FOUND", "financial year not found")
	ErrYearClosed      = errs.New("FINANCIAL_YEAR_CLOSED", "this financial year is already closed")
	ErrYearOpen        = errs.New("FINANCIAL_YEAR_OPEN", "this financial year is not closed")
	ErrYearNotOver     = errs.New("FINANCIAL_YEAR_NOT_OVER", "a financial year can be closed once its last day has passed")
	ErrEarlierYearOpen = errs.New("FINANCIAL_YEAR_EARLIER_OPEN", "close the earlier financial years first")
	ErrLaterYearClosed = errs.New("FINANCIAL_YEAR_LATER_CLOSED", "reopen the later financial year first")
	ErrVATFiledInYear  = errs.New("FINANCIAL_YEAR_VAT_FILED", "a VAT return in this year is filed, so the year cannot be reopened")
	ErrNoResultAccount = errs.New("FINANCIAL_YEAR_NO_RESULT_ACCOUNT", "the chart of accounts has no account for the year's result")
	ErrInvalidFreq     = errs.New("VAT_FREQUENCY_INVALID", "a VAT return is filed monthly, quarterly or yearly")
	// ErrStartMonthInvalid: a financial year starts on the first of a
	// month, 1 (January) to 12.
	ErrStartMonthInvalid = errs.New("FISCAL_YEAR_START_INVALID", "a financial year starts in a month from 1 (January) to 12 (December)")
	// ErrStartSplitsVAT: a new year would start inside a filed VAT period.
	ErrStartSplitsVAT = errs.New("FISCAL_YEAR_START_SPLITS_VAT", "a financial year from this month would start inside a filed VAT period")
)

// DefaultStartMonth is January: calendar years until the shop picks
// another month.
const DefaultStartMonth = 1

// Frequency is how often the shop files its VAT return.
type Frequency string

const (
	Monthly   Frequency = "month"
	Quarterly Frequency = "quarter"
	Yearly    Frequency = "year"
)

// DefaultFrequency is used until the shop picks one.
const DefaultFrequency = Quarterly

func (f Frequency) Valid() bool { return f == Monthly || f == Quarterly || f == Yearly }

// Year is a financial year. It is closed once its result is moved to the
// result account; ClosedBy is the user who closed it.
type Year struct {
	ID       string
	Start    time.Time
	End      time.Time
	ClosedAt *time.Time
	ClosedBy string
}

func (y Year) Range() (time.Time, time.Time) { return y.Start, y.End }
func (y Year) Closed() bool                  { return y.ClosedAt != nil }
func (y Year) contains(t time.Time) bool     { return !t.Before(y.Start) && !t.After(y.End) }

// VATPeriod is one VAT return's period. It is locked once filed. Its
// frequency is stored: a first period that starts late (1 November to 31
// December) could be a quarter's or a year's.
type VATPeriod struct {
	ID        string
	Start     time.Time
	End       time.Time
	Frequency Frequency
	FiledAt   *time.Time
}

func (p VATPeriod) Range() (time.Time, time.Time) { return p.Start, p.End }
func (p VATPeriod) Filed() bool                   { return p.FiledAt != nil }

// Lock is how far the books are locked: YearsTo is the last day of the
// last closed year, VATTo the last day of the last filed VAT period.
// BooksFrom is the day the books start, when the shop picked one: nothing
// is posted before it.
type Lock struct {
	YearsTo   *time.Time
	VATTo     *time.Time
	BooksFrom *time.Time
}

// LockOf reads the lock from the years and VAT periods.
func LockOf(years []Year, vat []VATPeriod) Lock {
	var l Lock
	for _, y := range years {
		if y.Closed() && (l.YearsTo == nil || y.End.After(*l.YearsTo)) {
			end := y.End
			l.YearsTo = &end
		}
	}
	for _, p := range vat {
		if p.Filed() && (l.VATTo == nil || p.End.After(*l.VATTo)) {
			end := p.End
			l.VATTo = &end
		}
	}
	return l
}

func later(a, b *time.Time) *time.Time {
	switch {
	case a == nil:
		return b
	case b == nil || !b.After(*a):
		return a
	}
	return b
}

// Date is the last locked day, or nil when nothing is locked.
func (l Lock) Date() *time.Time {
	out := later(l.YearsTo, l.VATTo)
	if l.BooksFrom != nil {
		before := l.BooksFrom.AddDate(0, 0, -1)
		out = later(out, &before)
	}
	return out
}

// FirstOpen is the first day an entry can be posted on, or nil when
// nothing is locked.
func (l Lock) FirstOpen() *time.Time {
	if d := l.Date(); d != nil {
		next := d.AddDate(0, 0, 1)
		return &next
	}
	return nil
}

// Check refuses a date on or before the lock. A year's closing entry
// (and its reversal, when the year is reopened) books no VAT, so only
// closed years lock it.
func (l Lock) Check(date time.Time, closing bool) error {
	if l.BooksFrom != nil && date.Before(*l.BooksFrom) {
		return ErrBeforeBooks
	}
	lock := l.Date()
	if closing {
		lock = l.YearsTo
	}
	if lock != nil && !date.After(*lock) {
		return ErrLocked
	}
	return nil
}

// Open is date, or the first open day when date is locked.
func (l Lock) Open(date time.Time) time.Time {
	if first := l.FirstOpen(); first != nil && date.Before(*first) {
		return *first
	}
	return date
}

// Locked reports whether date is on or before the lock.
func (l Lock) Locked(date time.Time) bool { return l.Check(date, false) != nil }

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

// span is a stretch of days to have a year or VAT period for.
type span struct {
	start, end time.Time
	freq       Frequency
}

// diff keeps the existing ranges that match want, are locked, or lie
// before from (the open stretch), and says which to add and which to
// drop.
func diff[T interface{ Range() (time.Time, time.Time) }](from time.Time, want []span, have []T, keep func(T) bool, id func(T) string,
	freq func(T) Frequency, build func(span) T) (add []T, drop []string) {
	wanted := make(map[span]bool, len(want))
	for _, w := range want {
		wanted[w] = true
	}
	present := map[span]bool{}
	for _, h := range have {
		s, e := h.Range()
		k := span{s, e, freq(h)}
		if keep(h) || wanted[k] || e.Before(from) {
			present[k] = true
			continue
		}
		drop = append(drop, id(h))
	}
	for _, w := range want {
		if !present[w] {
			add = append(add, build(w))
		}
	}
	return add, drop
}

// anchor is where the open stretch starts: the day after the last locked
// range, or first when nothing is locked.
func anchor[T interface{ Range() (time.Time, time.Time) }](first time.Time, have []T, locked func(T) bool) time.Time {
	from := day(first)
	var last *time.Time
	for _, h := range have {
		if _, e := h.Range(); locked(h) && (last == nil || e.After(*last)) {
			end := e
			last = &end
		}
	}
	if last != nil {
		from = last.AddDate(0, 0, 1)
	}
	return from
}

// yearEnd is the last day of the financial year that starts on s, with
// years starting on the first of startMonth: the day before the next such
// first. A year starting off that day (the books' first day, or the first
// after a change of month) runs short to it.
func yearEnd(s time.Time, startMonth int) time.Time {
	next := time.Date(s.Year(), time.Month(startMonth), 1, 0, 0, 0, 0, time.UTC)
	if !next.After(s) {
		next = next.AddDate(1, 0, 0)
	}
	return next.AddDate(0, 0, -1)
}

// yearSpans are the years from the open stretch's start through until.
func yearSpans(first time.Time, startMonth int, have []Year, until time.Time) (time.Time, []span) {
	var want []span
	from := anchor(first, have, Year.Closed)
	for s := from; !s.After(day(until)); {
		e := yearEnd(s, startMonth)
		want = append(want, span{s, e, ""})
		s = e.AddDate(0, 0, 1)
	}
	return from, want
}

// PlanYears works out the financial years, each starting on the first of
// startMonth, from first (the books' first day) through the year of
// until. Closed years stay; an open year that no longer fits -- the first
// day moved back, or the start month changed -- is dropped and made again.
func PlanYears(first time.Time, startMonth int, have []Year, until time.Time) (add []Year, drop []string) {
	from, want := yearSpans(first, startMonth, have, until)
	return diff(from, want, have, Year.Closed, func(y Year) string { return y.ID }, func(Year) Frequency { return "" },
		func(s span) Year { return Year{Start: s.start, End: s.end} })
}

// CheckStartMonth says whether the open years can be laid out again from
// startMonth: closed years always stay, but no new year may start inside a
// filed VAT period.
func CheckStartMonth(startMonth int, first time.Time, years []Year, vat []VATPeriod, until time.Time) error {
	if startMonth < 1 || startMonth > 12 {
		return ErrStartMonthInvalid
	}
	from, want := yearSpans(first, startMonth, years, until)
	for _, w := range want {
		if !w.start.After(from) {
			continue
		}
		for _, p := range vat {
			if p.Filed() && p.Start.Before(w.start) && !p.End.Before(w.start) {
				return ErrStartSplitsVAT
			}
		}
	}
	return nil
}

// periodEnd is the last day of the month, quarter or year of t.
func periodEnd(f Frequency, t time.Time) time.Time {
	switch f {
	case Monthly:
		return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	case Yearly:
		return time.Date(t.Year(), time.December, 31, 0, 0, 0, 0, time.UTC)
	}
	q := (int(t.Month())-1)/3*3 + 3
	return time.Date(t.Year(), time.Month(q+1), 0, 0, 0, 0, 0, time.UTC)
}

// PlanVAT works out the VAT periods of frequency f from first through the
// period of until. Filed periods stay; the open ones after the last filed
// one follow f, so changing the frequency replaces them.
func PlanVAT(f Frequency, first time.Time, have []VATPeriod, until time.Time) (add []VATPeriod, drop []string) {
	var want []span
	from := anchor(first, have, VATPeriod.Filed)
	for s := from; !s.After(day(until)); {
		e := periodEnd(f, s)
		want = append(want, span{s, e, f})
		s = e.AddDate(0, 0, 1)
	}
	return diff(from, want, have, VATPeriod.Filed, func(p VATPeriod) string { return p.ID }, func(p VATPeriod) Frequency { return p.Frequency },
		func(s span) VATPeriod { return VATPeriod{Start: s.start, End: s.end, Frequency: s.freq} })
}

func sorted(years []Year) []Year {
	out := append([]Year(nil), years...)
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

func find(years []Year, id string) (int, []Year) {
	ys := sorted(years)
	for i, y := range ys {
		if y.ID == id {
			return i, ys
		}
	}
	return -1, ys
}

// YearOf is the year date falls in, or nil.
func YearOf(years []Year, date time.Time) *Year {
	for _, y := range years {
		if y.contains(date) {
			out := y
			return &out
		}
	}
	return nil
}

// CanClose says whether year id can be closed on today: it is over and
// every earlier year is closed.
func CanClose(years []Year, id string, today time.Time) error {
	i, ys := find(years, id)
	switch {
	case i < 0:
		return ErrYearNotFound
	case ys[i].Closed():
		return ErrYearClosed
	case !day(today).After(ys[i].End):
		return ErrYearNotOver
	}
	for _, y := range ys[:i] {
		if !y.Closed() {
			return ErrEarlierYearOpen
		}
	}
	return nil
}

// CanReopen says whether year id can be reopened: it is the last closed
// year and none of its VAT periods is filed.
func CanReopen(years []Year, vat []VATPeriod, id string) error {
	i, ys := find(years, id)
	switch {
	case i < 0:
		return ErrYearNotFound
	case !ys[i].Closed():
		return ErrYearOpen
	}
	for _, y := range ys[i+1:] {
		if y.Closed() {
			return ErrLaterYearClosed
		}
	}
	for _, p := range vat {
		if p.Filed() && !p.Start.After(ys[i].End) && !p.End.Before(ys[i].Start) {
			return ErrVATFiledInYear
		}
	}
	return nil
}

// AccountBalance is a profit-and-loss account's balance over a year
// (debit positive).
type AccountBalance struct {
	AccountID    string
	Code         string
	Name         string
	BalanceMinor int64
}

// ClosingLines are the lines of a year's closing entry: each
// profit-and-loss account brought back to zero and the difference -- the
// year's result, profit positive -- booked on the result account. No
// lines when nothing moved.
func ClosingLines(balances []AccountBalance, resultAccountID string) ([]journal.Line, int64) {
	var lines []journal.Line
	var sum int64
	for _, b := range balances {
		if b.BalanceMinor == 0 {
			continue
		}
		lines = append(lines, journal.Line{AccountID: b.AccountID, AmountMinor: -b.BalanceMinor})
		sum += b.BalanceMinor
	}
	if len(lines) == 0 {
		return nil, 0
	}
	if sum != 0 {
		lines = append(lines, journal.Line{AccountID: resultAccountID, AmountMinor: sum})
	}
	return lines, -sum
}

// Store keeps the years, VAT periods and the VAT frequency, scoped to the
// tenant in ctx by RLS.
type Store interface {
	Years(ctx context.Context) ([]Year, error)
	VATPeriods(ctx context.Context) ([]VATPeriod, error)
	// AddYears and DropYears change open years only; the database refuses
	// to drop a closed one.
	AddYears(ctx context.Context, ys []Year) error
	DropYears(ctx context.Context, ids []string) error
	AddVATPeriods(ctx context.Context, ps []VATPeriod) error
	DropVATPeriods(ctx context.Context, ids []string) error
	SetClosed(ctx context.Context, id string, at *time.Time, by string) error
	Frequency(ctx context.Context) (Frequency, error)
	SetFrequency(ctx context.Context, f Frequency) error
	// StartMonth is the month financial years start in (1 to 12),
	// DefaultStartMonth until the shop picks one.
	StartMonth(ctx context.Context) (int, error)
	SetStartMonth(ctx context.Context, month int) error
	// FirstDay is the books' first day: the day the shop picked
	// (BooksFrom), else the earlier of the first entry's date and the day
	// the chart was set up; nil without a chart.
	FirstDay(ctx context.Context) (*time.Time, error)
	// BooksFrom is the day the shop picked for its books to start; nil
	// when it picked none.
	BooksFrom(ctx context.Context) (*time.Time, error)
	// LastEntryDay is the latest entry date, or nil.
	LastEntryDay(ctx context.Context) (*time.Time, error)
	// Lock reads the lock as the database trigger does.
	Lock(ctx context.Context) (Lock, error)
	// LockYears holds the shop's years and VAT periods until the
	// transaction ends.
	LockYears(ctx context.Context) error
	// ProfitAndLoss is each profit-and-loss account's balance from from
	// through to.
	ProfitAndLoss(ctx context.Context, from, to time.Time) ([]AccountBalance, error)
}
