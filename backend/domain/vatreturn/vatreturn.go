// Package vatreturn works out a shop's Dutch VAT return, its EU sales
// listing (ICP) and its one-stop-shop (OSS) return from the journal: every
// journal line that carries a VAT code counts towards the boxes that code
// reports to.
package vatreturn

import (
	"context"
	"github.com/adirkuhn/commerceos/domain/vatnumber"
	"sort"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/vat"
)

var (
	ErrPeriodNotFound = errs.New("VAT_PERIOD_NOT_FOUND", "VAT period not found")
	// ErrPeriodNotOver: a return is filed once its period has ended.
	ErrPeriodNotOver = errs.New("VAT_PERIOD_NOT_OVER", "a VAT return can be filed once its period has ended")
	// ErrAlreadyFiled: the return of the period was filed before.
	ErrAlreadyFiled = errs.New("VAT_RETURN_ALREADY_FILED", "the VAT return of this period has been filed")
	// ErrEarlierOpen: returns are filed in order.
	ErrEarlierOpen = errs.New("VAT_RETURN_EARLIER_OPEN", "file the VAT returns of earlier periods first")
	// ErrNotFiled: a correction is for a filed period.
	ErrNotFiled = errs.New("VAT_RETURN_NOT_FILED", "this VAT period has not been filed yet")
	// ErrNothingToCorrect: no later change touches the filed period.
	ErrNothingToCorrect = errs.New("VAT_CORRECTION_EMPTY", "nothing has changed in this filed period")
	ErrUnknownBox       = errs.New("VAT_RETURN_UNKNOWN_BOX", "unknown VAT return box")
	// ErrNoChart: the books are not set up, so there is nothing to file.
	ErrNoChart = errs.New("VAT_RETURN_NO_BOOKS", "set up the chart of accounts first")
)

// Box is a box of the Dutch VAT return.
type Box string

// The boxes a VAT code can report to: turnover (and, for some, VAT) in
// rubrics 1 to 4, and input VAT in 5b. 5a, 5c and 5g are worked out from
// these and never stored.
const (
	Box1a Box = "1a"
	Box1b Box = "1b"
	Box1c Box = "1c"
	Box1d Box = "1d"
	Box1e Box = "1e"
	Box2a Box = "2a"
	Box3a Box = "3a"
	Box3b Box = "3b"
	Box3c Box = "3c"
	Box4a Box = "4a"
	Box4b Box = "4b"
	Box5b Box = "5b"
)

// Boxes lists the stored boxes in the order the return shows them.
var Boxes = []Box{Box1a, Box1b, Box1c, Box1d, Box1e, Box2a, Box3a, Box3b, Box3c, Box4a, Box4b, Box5b}

// ParseBox reads a box as named in an URL.
func ParseBox(s string) (Box, error) {
	for _, b := range Boxes {
		if string(b) == s {
			return b, nil
		}
	}
	return "", ErrUnknownBox
}

// HasVAT says whether a box carries VAT next to its turnover; 1e and the
// rubric 3 boxes are turnover only, 5b is VAT only.
func (b Box) HasVAT() bool {
	switch b {
	case Box1e, Box3a, Box3b, Box3c:
		return false
	}
	return true
}

// Counts says whether a line on side counts in the box: 5b counts VAT to
// reclaim; the others their turnover and, where they have one, VAT owed.
func (b Box) Counts(side Side) bool {
	switch side {
	case Input:
		return b == Box5b
	case Payable:
		return b != Box5b && b.HasVAT()
	}
	return b.HasTurnover()
}

// Sides are the sides that count in the box.
func (b Box) Sides() []Side {
	var out []Side
	for _, s := range []Side{Base, Payable, Input} {
		if b.Counts(s) {
			out = append(out, s)
		}
	}
	return out
}

// HasTurnover: every box but 5b.
func (b Box) HasTurnover() bool { return b != Box5b }

// SelfAssessed says whether VAT reported to these boxes is charged by the
// shop itself on a purchase (reverse charge in the Netherlands, purchases
// from the EU and imports): it is owed and reclaimed at once.
func SelfAssessed(boxes []string) bool {
	for _, b := range boxes {
		for _, s := range SelfAssessedBoxes {
			if Box(b) == s {
				return true
			}
		}
	}
	return false
}

// SelfAssessedBoxes are the boxes whose VAT the shop charges itself.
var SelfAssessedBoxes = []Box{Box2a, Box4a, Box4b}

// Side is where a journal line with a VAT code sits: on the turnover or
// cost (base), on VAT owed, or on VAT to reclaim.
type Side string

const (
	Base    Side = "base"
	Payable Side = "payable"
	Input   Side = "input"
)

// Row is the sum of a VAT code's journal lines on one side, debit
// positive.
type Row struct {
	Boxes       []string
	Kind        vat.Kind
	Side        Side
	AmountMinor int64
}

// Amounts is a box's turnover and VAT.
type Amounts struct {
	Turnover int64 `json:"turnover"`
	VAT      int64 `json:"vat"`
}

// Return is the boxes in minor units, before rounding.
type Return map[Box]Amounts

// Compute adds the rows up per box. Sales (and journal) codes report the
// credit side, purchase codes the debit side, as amounts the shop sold or
// bought; VAT owed counts in the code's VAT boxes, VAT to reclaim in 5b.
func Compute(rows []Row) Return {
	out := Return{}
	for _, r := range rows {
		for _, name := range r.Boxes {
			b := Box(name)
			if _, err := ParseBox(name); err != nil {
				continue
			}
			a := out[b]
			switch {
			case b == Box5b:
				if r.Side == Input {
					a.VAT += r.AmountMinor
				}
			case r.Side == Base && b.HasTurnover():
				if r.Kind == vat.Purchase {
					a.Turnover += r.AmountMinor
				} else {
					a.Turnover -= r.AmountMinor
				}
			case r.Side == Payable && b.HasVAT():
				a.VAT -= r.AmountMinor
			}
			out[b] = a
		}
	}
	return out
}

// Whole is a return in whole euros, as filed.
type Whole map[Box]Amounts

// Round makes whole euros the way the tax office allows, in the shop's
// favour: turnover towards zero, VAT owed down and VAT to reclaim (5b) up.
func (r Return) Round() Whole {
	out := Whole{}
	for b, a := range r {
		w := Amounts{Turnover: a.Turnover / 100}
		if b == Box5b {
			w.VAT = ceilDiv(a.VAT, 100)
		} else {
			w.VAT = floorDiv(a.VAT, 100)
		}
		if w != (Amounts{}) {
			out[b] = w
		}
	}
	return out
}

func floorDiv(n, d int64) int64 {
	q := n / d
	if n%d != 0 && n < 0 {
		q--
	}
	return q
}

func ceilDiv(n, d int64) int64 {
	q := n / d
	if n%d != 0 && n > 0 {
		q++
	}
	return q
}

// Owed is box 5a: the VAT of rubrics 1 to 4.
func (w Whole) Owed() int64 {
	var sum int64
	for b, a := range w {
		if b != Box5b {
			sum += a.VAT
		}
	}
	return sum
}

// Reclaim is box 5b.
func (w Whole) Reclaim() int64 { return w[Box5b].VAT }

// Payable is box 5g (5c without the small-business relief): what the shop
// pays, or gets back when negative.
func (w Whole) Payable() int64 { return w.Owed() - w.Reclaim() }

// SuppletieThresholdEuros: a correction of more than this much VAT is
// filed as a supplementary return (suppletie); a smaller one may go into
// the next return.
const SuppletieThresholdEuros = 1000

// NeedsSuppletie says whether a correction has to be filed on its own.
func (w Whole) NeedsSuppletie() bool {
	p := w.Payable()
	if p < 0 {
		p = -p
	}
	return p > SuppletieThresholdEuros
}

// Empty says whether no box has an amount.
func (w Whole) Empty() bool {
	for _, a := range w {
		if a != (Amounts{}) {
			return false
		}
	}
	return true
}

// Filing is a filed return or correction: when and by whom, and the boxes
// as filed.
type Filing struct {
	ID      string
	FiledAt time.Time
	FiledBy string
	Boxes   Whole
	// Elsewhere says the return was filed outside CommerceOS (with the
	// bookkeeping app the shop used before); Boxes are then the journal's
	// amounts when it was marked, kept so later corrections show.
	Elsewhere bool
}

// Period is a VAT period as the return sees it.
type Period struct {
	ID       string
	Start    time.Time
	End      time.Time
	Filed    *Filing
	Corrects []Filing
}

// CanFile checks that period id may be filed on today: it is over, not
// filed, and every earlier period is filed.
func CanFile(ps []Period, id string, today time.Time) error {
	var p *Period
	for i := range ps {
		if ps[i].ID == id {
			p = &ps[i]
		}
	}
	if p == nil {
		return ErrPeriodNotFound
	}
	if p.Filed != nil {
		return ErrAlreadyFiled
	}
	if !today.After(p.End) {
		return ErrPeriodNotOver
	}
	for _, o := range ps {
		if o.End.Before(p.Start) && o.Filed == nil {
			return ErrEarlierOpen
		}
	}
	return nil
}

// FiledElsewhere lists, oldest first, the periods to mark filed elsewhere
// when the shop says it filed every return through period id outside
// CommerceOS: id and every earlier period not filed yet. Period id must
// have ended on today and not be filed.
func FiledElsewhere(ps []Period, id string, today time.Time) ([]Period, error) {
	var through *Period
	for i := range ps {
		if ps[i].ID == id {
			through = &ps[i]
		}
	}
	if through == nil {
		return nil, ErrPeriodNotFound
	}
	if through.Filed != nil {
		return nil, ErrAlreadyFiled
	}
	if !today.After(through.End) {
		return nil, ErrPeriodNotOver
	}
	var out []Period
	for _, p := range ps {
		if p.Filed == nil && !p.Start.After(through.Start) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// Line is a journal line counted in a box, for a box's drill-down.
type Line struct {
	EntryID     string
	EntryDate   time.Time
	Description string
	SourceType  string
	SourceID    string
	AccountCode string
	AccountName string
	VATCodeName string
	Side        Side
	AmountMinor int64
}

// LineQuery picks a page of the journal lines counted in a box.
type LineQuery struct {
	Box Box
	// Correction: the lines of the period's pending correction instead.
	Correction bool
	// IncludeCancelled: also the lines of an entry and its reversal that
	// are both listed, which add up to nothing.
	IncludeCancelled bool
	Page             int
	PerPage          int
}

// LinePage is a page of a box's lines. Total counts the lines of every
// page; Cancelled those that cancel out, shown or not.
type LinePage struct {
	Lines     []Line
	Total     int
	Cancelled int
}

// ICPRow is the EU turnover of one sales invoice's VAT code (box 3b),
// credit positive, with the customer's VAT number as invoiced.
type ICPRow struct {
	Country   string
	VATNumber string
	Services  bool
	// AmountMinor is the turnover, credit positive.
	AmountMinor int64
	EntryID     string
	Description string
}

// ICPLine is one customer of the EU sales listing, in whole euros.
type ICPLine struct {
	Country   string
	VATNumber string
	Goods     int64
	Services  int64
}

// ICPMissing is box 3b turnover without a VAT number to list it under.
type ICPMissing struct {
	EntryID     string
	Description string
	AmountMinor int64
}

// ICP lists the EU customers per VAT number, goods and services apart,
// and the turnover that cannot be listed for want of a VAT number.
func ICP(rows []ICPRow) ([]ICPLine, []ICPMissing) {
	type key struct{ country, number string }
	sums := map[key]*[2]int64{}
	var keys []key
	missing := map[string]*ICPMissing{}
	var missingOrder []string
	for _, r := range rows {
		number := normaliseVATNumber(r.VATNumber)
		if number == "" {
			m, ok := missing[r.EntryID]
			if !ok {
				m = &ICPMissing{EntryID: r.EntryID, Description: r.Description}
				missing[r.EntryID] = m
				missingOrder = append(missingOrder, r.EntryID)
			}
			m.AmountMinor += r.AmountMinor
			continue
		}
		country := strings.ToUpper(r.Country)
		if len(number) > 2 && number[0] >= 'A' && number[0] <= 'Z' && number[1] >= 'A' && number[1] <= 'Z' {
			country = number[:2]
		}
		k := key{country, number}
		s, ok := sums[k]
		if !ok {
			s = &[2]int64{}
			sums[k] = s
			keys = append(keys, k)
		}
		if r.Services {
			s[1] += r.AmountMinor
		} else {
			s[0] += r.AmountMinor
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].country != keys[j].country {
			return keys[i].country < keys[j].country
		}
		return keys[i].number < keys[j].number
	})
	var out []ICPLine
	for _, k := range keys {
		s := sums[k]
		l := ICPLine{Country: k.country, VATNumber: k.number, Goods: s[0] / 100, Services: s[1] / 100}
		if l.Goods != 0 || l.Services != 0 {
			out = append(out, l)
		}
	}
	var miss []ICPMissing
	for _, id := range missingOrder {
		if missing[id].AmountMinor != 0 {
			miss = append(miss, *missing[id])
		}
	}
	return out, miss
}

func normaliseVATNumber(s string) string { return vatnumber.Normalize(s) }

// Store reads the journal for the return and keeps filings. It runs in
// the caller's tenant transaction.
type Store interface {
	// Periods are the shop's VAT periods with their filings.
	Periods(ctx context.Context) ([]Period, error)
	// Rows sums the VAT lines of the entries dated from through to,
	// leaving out those a filed correction took.
	Rows(ctx context.Context, from, to time.Time) ([]Row, error)
	// CorrectionRows sums the VAT lines of the open entries that change
	// filed period p and no correction took yet; ids are those entries.
	CorrectionRows(ctx context.Context, p Period) (rows []Row, ids []string, err error)
	// ChangedSinceFiled tells, of filed periods ps, which have open
	// entries that change them (as CorrectionRows has them): true by
	// period id. One read, however many periods.
	ChangedSinceFiled(ctx context.Context, ps []Period) (map[string]bool, error)
	// Lines is a page of the lines counted in a box of period p (or, with
	// q.Correction, of the correction entries of p), oldest first.
	Lines(ctx context.Context, p Period, q LineQuery) (LinePage, error)
	ICPRows(ctx context.Context, from, to time.Time) ([]ICPRow, error)
	// File marks period id filed with its boxes.
	File(ctx context.Context, id string, f Filing) error
	// RowsPerPeriod is Rows of each of periods ps, by period id, read in
	// one pass.
	RowsPerPeriod(ctx context.Context, ps []Period) (map[string][]Row, error)
	// FileAll marks every period in filings (by id) filed at once; none
	// of them may be filed yet (ErrAlreadyFiled).
	FileAll(ctx context.Context, filings map[string]Filing) error
	// AddCorrection keeps a filed correction of period id and the entries
	// it took.
	AddCorrection(ctx context.Context, id string, f Filing, entryIDs []string) (string, error)
}
