// Package periods runs the use cases of a shop's financial years and VAT
// periods: keeping them laid out from the books' first day through
// today, choosing how often the VAT return is filed, and closing and
// reopening a year.
package periods

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrOwnerOnly: only the shop's owner reopens a closed year.
// ErrNoShop: the caller's token names no shop to keep the books of.
var ErrNoShop = errs.New("PERIODS_NO_SHOP", "choose a shop to work on its financial years and VAT periods")

var ErrOwnerOnly = errs.New("FINANCIAL_YEAR_OWNER_ONLY", "only the shop's owner can reopen a closed financial year")

// Poster posts and reverses journal entries (application/journal.Poster).
type Poster interface {
	Post(ctx context.Context, d journal.Draft) (*journal.Entry, error)
	Reverse(ctx context.Context, id string, date time.Time) (*journal.Entry, error)
}

// Entries finds journal entries (journal.Reader).
type Entries interface {
	List(ctx context.Context, f journal.Filter) ([]journal.Entry, int, error)
}

// Chart lists the shop's ledger accounts (ledger.Repository).
type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
}

// Distribution adds to a year's closing entry the lines that move its
// result on from the result account -- a partnership's result to the
// partners' capital (application/owners). A coded error (errs.Coded)
// says why the year cannot be closed yet.
type Distribution interface {
	ClosingLines(ctx context.Context, y periods.Year, resultAccountID string, resultMinor int64) ([]journal.Line, error)
}

// Deps are what the service needs.
type Deps struct {
	DB      *gorm.DB
	Store   periods.Store
	Books   BooksStart
	Poster  Poster
	Entries Entries
	Chart   Chart
	Outbox  eventrecord.Enqueuer
	Now     func() time.Time
	// Reopened finds invoices reopened from issued, which hold a year
	// open until issued again; nil checks none.
	Reopened periods.ReopenedInvoices
	// Distribution moves the result on at the close; nil keeps it on the
	// result account.
	Distribution Distribution
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

// Overview is the shop's years and VAT periods and the lock they make.
type Overview struct {
	Years     []periods.Year
	VAT       []periods.VATPeriod
	Frequency periods.Frequency
	// StartMonth is the month the financial years start in.
	StartMonth int
	// BooksFrom is the day the shop picked for its books to start, or nil.
	BooksFrom *time.Time
	Lock      periods.Lock
	// Today is the day the years were laid out on, for CanClose.
	Today time.Time
}

// Preview is what closing a year would post.
type Preview struct {
	Year     periods.Year
	Balances []periods.AccountBalance
	// ResultMinor is the year's result, profit positive.
	ResultMinor   int64
	ResultAccount *ledger.Account
	// Distribution are the lines that move the result on, after the
	// profit-and-loss lines in the same closing entry.
	Distribution []journal.Line
	// Blocked says why the year cannot be closed now, or nil.
	Blocked error
}

func (s *Service) today() time.Time {
	n := s.d.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) run(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	// A shop's periods are its own: a super admin works on the shop of
	// their token as that shop, with the row security on, so no query
	// here reads or changes another shop's years, periods or journal.
	id := tenant.IDFromContext(ctx)
	if id == "" {
		return fmt.Errorf("%s: %w", op, ErrNoShop)
	}
	if err := tenant.WithTenant(tenant.AsTenant(ctx, id), s.d.DB, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// layOut adds the years and VAT periods missing through today (or the
// last entry, if later) and drops open ones that no longer fit. A shop
// without a chart of accounts has none.
func (s *Service) layOut(ctx context.Context) (Overview, error) {
	if err := s.d.Store.LockYears(ctx); err != nil {
		return Overview{}, err
	}
	out := Overview{Today: s.today()}
	freq, err := s.d.Store.Frequency(ctx)
	if err != nil {
		return out, err
	}
	out.Frequency = freq
	if out.StartMonth, err = s.d.Store.StartMonth(ctx); err != nil {
		return out, err
	}
	if out.BooksFrom, err = s.d.Store.BooksFrom(ctx); err != nil {
		return out, err
	}
	first, err := s.d.Store.FirstDay(ctx)
	if err != nil {
		return out, err
	}
	if first != nil {
		until := out.Today
		if last, err := s.d.Store.LastEntryDay(ctx); err != nil {
			return out, err
		} else if last != nil && last.After(until) {
			until = *last
		}
		if err := s.planYears(ctx, *first, out.StartMonth, until); err != nil {
			return out, err
		}
		if err := s.planVAT(ctx, freq, *first, until); err != nil {
			return out, err
		}
	}
	if out.Years, err = s.d.Store.Years(ctx); err != nil {
		return out, err
	}
	if out.VAT, err = s.d.Store.VATPeriods(ctx); err != nil {
		return out, err
	}
	out.Lock = periods.LockOf(out.Years, out.VAT)
	out.Lock.BooksFrom = out.BooksFrom
	return out, nil
}

//events:none laying out years and VAT periods follows the calendar; closing, reopening and changing the frequency record theirs
func (s *Service) planYears(ctx context.Context, first time.Time, startMonth int, until time.Time) error {
	have, err := s.d.Store.Years(ctx)
	if err != nil {
		return err
	}
	add, drop := periods.PlanYears(first, startMonth, have, until)
	if len(drop) > 0 {
		if err := s.d.Store.DropYears(ctx, drop); err != nil {
			return err
		}
	}
	if len(add) > 0 {
		return s.d.Store.AddYears(ctx, add)
	}
	return nil
}

func (s *Service) planVAT(ctx context.Context, f periods.Frequency, first, until time.Time) error {
	have, err := s.d.Store.VATPeriods(ctx)
	if err != nil {
		return err
	}
	add, drop := periods.PlanVAT(f, first, have, until)
	if len(drop) > 0 {
		if err := s.d.Store.DropVATPeriods(ctx, drop); err != nil {
			return err
		}
	}
	if len(add) > 0 {
		return s.d.Store.AddVATPeriods(ctx, add)
	}
	return nil
}

// Overview lays out the years and VAT periods and returns them.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	var out Overview
	err := s.run(ctx, "periodsOverview", func(ctx context.Context) error {
		var err error
		out, err = s.layOut(ctx)
		return err
	})
	return out, err
}

// Lock is how far the books are locked.
func (s *Service) Lock(ctx context.Context) (periods.Lock, error) {
	var out periods.Lock
	err := s.run(ctx, "periodLock", func(ctx context.Context) error {
		var err error
		out, err = s.d.Store.Lock(ctx)
		return err
	})
	return out, err
}

// SetFrequency changes how often the VAT return is filed. Filed periods
// stay as they are; the open ones after them are laid out again.
func (s *Service) SetFrequency(ctx context.Context, f periods.Frequency) (Overview, error) {
	if !f.Valid() {
		return Overview{}, periods.ErrInvalidFreq
	}
	var out Overview
	err := s.run(ctx, "setVATFrequency", func(ctx context.Context) error {
		if err := s.d.Store.LockYears(ctx); err != nil {
			return err
		}
		was, err := s.d.Store.Frequency(ctx)
		if err != nil {
			return err
		}
		if err := s.d.Store.SetFrequency(ctx, f); err != nil {
			return err
		}
		if out, err = s.layOut(ctx); err != nil {
			return err
		}
		if was == f {
			return nil
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.VATFrequencyChanged, tenant.IDFromContext(ctx),
			eventrecord.Data{"frequency": string(f), "previous": string(was)})
	})
	return out, err
}

// SetStartMonth changes the month the financial years start in. Closed
// years stay as they are; the open ones after them are laid out again from
// the new month (the first of them may run short to it). Refused when a
// new year would start inside a filed VAT period.
func (s *Service) SetStartMonth(ctx context.Context, month int) (Overview, error) {
	if month < 1 || month > 12 {
		return Overview{}, periods.ErrStartMonthInvalid
	}
	var out Overview
	err := s.run(ctx, "setFiscalYearStart", func(ctx context.Context) error {
		ov, err := s.layOut(ctx)
		if err != nil {
			return err
		}
		was := ov.StartMonth
		if was == month {
			out = ov
			return nil
		}
		first, err := s.d.Store.FirstDay(ctx)
		if err != nil {
			return err
		}
		if first != nil {
			until := ov.Today
			if len(ov.Years) > 0 {
				until = latestEnd(ov.Years)
			}
			if err := periods.CheckStartMonth(month, *first, ov.Years, ov.VAT, until); err != nil {
				return err
			}
		}
		if err := s.d.Store.SetStartMonth(ctx, month); err != nil {
			return err
		}
		if out, err = s.layOut(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.FiscalYearStartChanged, tenant.IDFromContext(ctx),
			eventrecord.Data{"start_month": month, "previous": was})
	})
	return out, err
}

// latestEnd is the last day of the latest year.
func latestEnd(years []periods.Year) time.Time {
	var out time.Time
	for _, y := range years {
		if y.End.After(out) {
			out = y.End
		}
	}
	return out
}

func (s *Service) resultAccount(ctx context.Context) (*ledger.Account, error) {
	chart, err := s.d.Chart.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(chart) == 0 {
		return nil, ledger.ErrNotSetUp
	}
	for _, a := range chart {
		if a.Role == ledger.RoleResult {
			out := a
			return &out, nil
		}
	}
	return nil, periods.ErrNoResultAccount
}

func (s *Service) preview(ctx context.Context, ov Overview, id string) (Preview, error) {
	var out Preview
	y := find(ov.Years, id)
	if y == nil {
		return out, periods.ErrYearNotFound
	}
	out.Year = *y
	out.Blocked = periods.CanClose(ov.Years, id, ov.Today)
	if out.Blocked == nil && s.d.Reopened != nil {
		numbers, err := s.d.Reopened.KeptNumbersBetween(ctx, y.Start, y.End)
		if err != nil {
			return out, err
		}
		out.Blocked = periods.CheckNoReopened(numbers)
	}
	acc, err := s.resultAccount(ctx)
	if err != nil {
		return out, err
	}
	out.ResultAccount = acc
	if out.Balances, err = s.d.Store.ProfitAndLoss(ctx, y.Start, y.End); err != nil {
		return out, err
	}
	_, out.ResultMinor = periods.ClosingLines(out.Balances, acc.ID)
	if s.d.Distribution != nil {
		lines, err := s.d.Distribution.ClosingLines(ctx, out.Year, acc.ID, out.ResultMinor)
		var coded *errs.Coded
		switch {
		case errors.As(err, &coded):
			if out.Blocked == nil {
				out.Blocked = err
			}
		case err != nil:
			return out, err
		}
		out.Distribution = lines
	}
	return out, nil
}

func find(years []periods.Year, id string) *periods.Year {
	for _, y := range years {
		if y.ID == id {
			out := y
			return &out
		}
	}
	return nil
}

// ClosingPreview is what closing year id would post, and why it cannot be
// closed yet, if so.
func (s *Service) ClosingPreview(ctx context.Context, id string) (Preview, error) {
	var out Preview
	err := s.run(ctx, "financialYearClosingPreview", func(ctx context.Context) error {
		ov, err := s.layOut(ctx)
		if err != nil {
			return err
		}
		out, err = s.preview(ctx, ov, id)
		return err
	})
	return out, err
}

// Close closes year id: its result is moved to the result account by a
// closing entry on its last day, and nothing can be posted in it after.
func (s *Service) Close(ctx context.Context, id string) (periods.Year, error) {
	var out periods.Year
	err := s.run(ctx, "closeFinancialYear", func(ctx context.Context) error {
		ov, err := s.layOut(ctx)
		if err != nil {
			return err
		}
		p, err := s.preview(ctx, ov, id)
		if err != nil {
			return err
		}
		if p.Blocked != nil {
			return p.Blocked
		}
		lines, result := periods.ClosingLines(p.Balances, p.ResultAccount.ID)
		lines = append(lines, p.Distribution...)
		var entryID string
		if len(lines) > 0 {
			e, err := s.d.Poster.Post(ctx, journal.Draft{Kind: journal.KindClosing, Date: p.Year.End, Lines: lines})
			if err != nil {
				return err
			}
			entryID = e.ID
		}
		at := s.d.Now().UTC()
		by := tenant.UserIDFromContext(ctx)
		if err := s.d.Store.SetClosed(ctx, id, &at, by); err != nil {
			return err
		}
		out = p.Year
		out.ClosedAt, out.ClosedBy = &at, by
		data := eventrecord.Data{"start_date": p.Year.Start.Format(time.DateOnly), "end_date": p.Year.End.Format(time.DateOnly),
			"result_minor_units": result}
		if entryID != "" {
			data["closing_entry_id"] = entryID
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.FinancialYearClosed, id, data)
	})
	return out, err
}

// Reopen reopens year id, the last closed one, for its owner: its closing
// entry is reversed on the same day.
func (s *Service) Reopen(ctx context.Context, id string) (periods.Year, error) {
	if !tenant.IsTenantOwner(ctx) {
		return periods.Year{}, ErrOwnerOnly
	}
	var out periods.Year
	err := s.run(ctx, "reopenFinancialYear", func(ctx context.Context) error {
		ov, err := s.layOut(ctx)
		if err != nil {
			return err
		}
		if err := periods.CanReopen(ov.Years, ov.VAT, id); err != nil {
			return err
		}
		y := find(ov.Years, id)
		if err := s.d.Store.SetClosed(ctx, id, nil, ""); err != nil {
			return err
		}
		end := y.End
		closings, _, err := s.d.Entries.List(ctx, journal.Filter{Kind: journal.KindClosing, From: &end, To: &end, PerPage: 10})
		if err != nil {
			return err
		}
		reversed := 0
		for _, c := range closings {
			if c.ReversedByID != "" {
				continue
			}
			if _, err := s.d.Poster.Reverse(ctx, c.ID, end); err != nil {
				return err
			}
			reversed++
		}
		out = *y
		out.ClosedAt, out.ClosedBy = nil, ""
		return eventrecord.Record(ctx, s.d.Outbox, events.FinancialYearReopened, id, eventrecord.Data{
			"start_date": y.Start.Format(time.DateOnly), "end_date": y.End.Format(time.DateOnly), "reversed_entries": reversed})
	})
	return out, err
}
