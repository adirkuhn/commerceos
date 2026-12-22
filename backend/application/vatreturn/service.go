// Package vatreturn runs the use cases of a shop's VAT returns: the Dutch
// return per VAT period (worked out from the journal, filed by hand and
// then locked), its corrections, the EU sales listing (ICP) and the
// quarterly one-stop-shop (OSS) return with its threshold and rates.
package vatreturn

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/domain/periods"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrOwnerOnly: only the shop's owner says returns were filed elsewhere.
var ErrOwnerOnly = errs.New("VAT_RETURN_OWNER_ONLY", "only the shop's owner can mark VAT returns as filed elsewhere")

// Layout lays out the shop's VAT periods through today
// (application/periods); it runs its own transaction.
type Layout interface {
	LayOut(ctx context.Context) error
}

// Codes are the shop's VAT codes.
type Codes interface {
	List(ctx context.Context) ([]vat.Code, error)
	CreateAll(ctx context.Context, codes []vat.Code) error
	SetRate(ctx context.Context, id string, rate int) (vat.Code, error)
}

// Deps are what the service needs.
type Deps struct {
	DB      *gorm.DB
	Store   vatreturn.Store
	OSS     vatreturn.OSSStore
	Layout  Layout
	Codes   Codes
	Profile settingsDomain.CompanyProfileRepository
	// Checks are the shop's VIES answers, shown on the EU sales listing;
	// optional.
	Checks lookups.VATCheckRepository
	// Revenue links new OSS codes to the chart's distance sales account
	// (bookkeeping.RevenueLinker); optional.
	Revenue RevenueLinker
	Outbox  eventrecord.Enqueuer
	Now     func() time.Time
	// Reopened finds invoices reopened from issued, which hold a period
	// open until issued again; nil checks none.
	Reopened periods.ReopenedInvoices
}

// RevenueLinker gives sales codes their revenue account.
type RevenueLinker interface {
	Link(ctx context.Context) error
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

func (s *Service) today() time.Time {
	n := s.d.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) run(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	if err := tenant.WithTenant(ctx, s.d.DB, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// Status is where a VAT period's return stands.
type Status string

const (
	// Open: the period has not ended.
	Open Status = "open"
	// Due: the period has ended and its return is not filed.
	Due   Status = "due"
	Filed Status = "filed"
)

// Correction is what later changes did to a filed period, not yet filed
// as a correction.
type Correction struct {
	Boxes          vatreturn.Whole
	Entries        int
	NeedsSuppletie bool
	entryIDs       []string
}

// Summary is a VAT period in the list of returns.
type Summary struct {
	Period vatreturn.Period
	Status Status
	// Boxes are as filed for a filed period, else as the journal has them
	// now.
	Boxes vatreturn.Whole
	// Changed says later changes touched a filed period: a correction is
	// pending.
	Changed bool
	// Correction is that pending correction; set on a period's own page
	// (Return), not in the list.
	Correction *Correction
}

// Detail is one period's return.
type Detail struct {
	Summary
	// Now is the return as the journal has it today; for a filed period it
	// matches the filed boxes unless a filed correction took entries.
	Now vatreturn.Whole
	// CanFile is nil when the return can be filed today, else why not.
	CanFile error
}

func (s *Service) status(p vatreturn.Period) Status {
	switch {
	case p.Filed != nil:
		return Filed
	case s.today().After(p.End):
		return Due
	}
	return Open
}

// summary is period p's return for its own page: the boxes as the journal
// has them now and, for a filed period, its pending correction.
func (s *Service) summary(ctx context.Context, p vatreturn.Period) (Summary, vatreturn.Whole, error) {
	out := Summary{Period: p, Status: s.status(p)}
	rows, err := s.d.Store.Rows(ctx, p.Start, p.End)
	if err != nil {
		return out, nil, err
	}
	now := vatreturn.Compute(rows).Round()
	out.Boxes = now
	if p.Filed != nil {
		out.Boxes = p.Filed.Boxes
		c, err := s.correction(ctx, p)
		if err != nil {
			return out, nil, err
		}
		out.Correction, out.Changed = c, c != nil
	}
	return out, now, nil
}

func (s *Service) correction(ctx context.Context, p vatreturn.Period) (*Correction, error) {
	rows, ids, err := s.d.Store.CorrectionRows(ctx, p)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	w := vatreturn.Compute(rows).Round()
	return &Correction{Boxes: w, Entries: len(ids), NeedsSuppletie: w.NeedsSuppletie(), entryIDs: ids}, nil
}

func (s *Service) layOut(ctx context.Context) error {
	if s.d.Layout == nil {
		return nil
	}
	return s.d.Layout.LayOut(ctx)
}

// Returns lists the shop's VAT periods, newest first, with their returns.
func (s *Service) Returns(ctx context.Context) ([]Summary, error) {
	if err := s.layOut(ctx); err != nil {
		return nil, err
	}
	var out []Summary
	err := s.run(ctx, "vatReturns", func(ctx context.Context) error {
		var err error
		out, err = s.returns(ctx)
		return err
	})
	return out, err
}

// returns is the list: a filed period shows its boxes as filed and only
// whether it changed since (one read for them all); the open periods'
// boxes come in one read too. Corrections are worked out on a period's
// own page, so the list costs the same however many periods are filed.
func (s *Service) returns(ctx context.Context) ([]Summary, error) {
	ps, err := s.d.Store.Periods(ctx)
	if err != nil {
		return nil, err
	}
	var open, filed []vatreturn.Period
	for _, p := range ps {
		if p.Filed != nil {
			filed = append(filed, p)
		} else {
			open = append(open, p)
		}
	}
	rows := map[string][]vatreturn.Row{}
	if len(open) > 0 {
		if rows, err = s.d.Store.RowsPerPeriod(ctx, open); err != nil {
			return nil, err
		}
	}
	changed := map[string]bool{}
	if len(filed) > 0 {
		if changed, err = s.d.Store.ChangedSinceFiled(ctx, filed); err != nil {
			return nil, err
		}
	}
	out := make([]Summary, 0, len(ps))
	for i := len(ps) - 1; i >= 0; i-- {
		p := ps[i]
		sum := Summary{Period: p, Status: s.status(p)}
		if p.Filed != nil {
			sum.Boxes, sum.Changed = p.Filed.Boxes, changed[p.ID]
		} else {
			sum.Boxes = vatreturn.Compute(rows[p.ID]).Round()
		}
		out = append(out, sum)
	}
	return out, nil
}

// FileElsewhere marks, for the shop's owner, period throughID and every
// earlier period not filed yet as filed outside CommerceOS: returns the
// shop filed with the bookkeeping app it used before. They are locked
// like filed periods and keep their boxes as the journal has them now, so
// later changes show as corrections. It returns the list of returns, which
// works out no correction (see returns).
func (s *Service) FileElsewhere(ctx context.Context, throughID string) ([]Summary, error) {
	if !tenant.IsTenantOwner(ctx) {
		return nil, ErrOwnerOnly
	}
	if err := s.layOut(ctx); err != nil {
		return nil, err
	}
	var out []Summary
	err := s.run(ctx, "fileVATReturnsElsewhere", func(ctx context.Context) error {
		ps, err := s.d.Store.Periods(ctx)
		if err != nil {
			return err
		}
		marked, err := vatreturn.FiledElsewhere(ps, throughID, s.today())
		if err != nil {
			return err
		}
		if len(marked) > 0 {
			blocked, err := s.checkReopened(ctx, marked[0].Start, marked[len(marked)-1].End)
			if err != nil {
				return err
			}
			if blocked != nil {
				return blocked
			}
		}
		rows, err := s.d.Store.RowsPerPeriod(ctx, marked)
		if err != nil {
			return err
		}
		at, by := s.d.Now().UTC(), tenant.UserIDFromContext(ctx)
		filings := make(map[string]vatreturn.Filing, len(marked))
		for _, p := range marked {
			filings[p.ID] = vatreturn.Filing{FiledAt: at, FiledBy: by, Boxes: vatreturn.Compute(rows[p.ID]).Round(), Elsewhere: true}
		}
		if err := s.d.Store.FileAll(ctx, filings); err != nil {
			return err
		}
		for _, p := range marked {
			if err := eventrecord.Record(ctx, s.d.Outbox, events.VATReturnFiledElsewhere, p.ID, eventrecord.Data{
				"start_date": p.Start.Format(time.DateOnly), "end_date": p.End.Format(time.DateOnly)}); err != nil {
				return err
			}
		}
		out, err = s.returns(ctx)
		return err
	})
	return out, err
}

func find(ps []vatreturn.Period, id string) (vatreturn.Period, error) {
	for _, p := range ps {
		if p.ID == id {
			return p, nil
		}
	}
	return vatreturn.Period{}, vatreturn.ErrPeriodNotFound
}

func (s *Service) detail(ctx context.Context, id string) (Detail, []vatreturn.Period, error) {
	ps, err := s.d.Store.Periods(ctx)
	if err != nil {
		return Detail{}, nil, err
	}
	p, err := find(ps, id)
	if err != nil {
		return Detail{}, nil, err
	}
	sum, now, err := s.summary(ctx, p)
	if err != nil {
		return Detail{}, nil, err
	}
	canFile := vatreturn.CanFile(ps, id, s.today())
	if canFile == nil {
		if canFile, err = s.checkReopened(ctx, p.Start, p.End); err != nil {
			return Detail{}, nil, err
		}
	}
	return Detail{Summary: sum, Now: now, CanFile: canFile}, ps, nil
}

// checkReopened refuses filing a return while an invoice reopened from
// issued is dated from from through to: filing would lock it out.
func (s *Service) checkReopened(ctx context.Context, from, to time.Time) (blocked, err error) {
	if s.d.Reopened == nil {
		return nil, nil
	}
	numbers, err := s.d.Reopened.KeptNumbersBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return periods.CheckNoReopened(numbers), nil
}

// Return is period id's return.
func (s *Service) Return(ctx context.Context, id string) (Detail, error) {
	var out Detail
	err := s.run(ctx, "vatReturn", func(ctx context.Context) error {
		var err error
		out, _, err = s.detail(ctx, id)
		return err
	})
	return out, err
}

// File marks period id's return filed with its boxes as the journal has
// them now; the period is locked from then on.
func (s *Service) File(ctx context.Context, id string) (Detail, error) {
	var out Detail
	err := s.run(ctx, "fileVATReturn", func(ctx context.Context) error {
		d, _, err := s.detail(ctx, id)
		if err != nil {
			return err
		}
		if d.CanFile != nil {
			return d.CanFile
		}
		f := vatreturn.Filing{FiledAt: s.d.Now().UTC(), FiledBy: tenant.UserIDFromContext(ctx), Boxes: d.Now}
		if err := s.d.Store.File(ctx, id, f); err != nil {
			return err
		}
		if out, _, err = s.detail(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.VATReturnFiled, id, eventrecord.Data{
			"start_date": d.Period.Start.Format(time.DateOnly), "end_date": d.Period.End.Format(time.DateOnly), "payable_euros": d.Now.Payable()})
	})
	return out, err
}

// FileCorrection files the pending correction of filed period id: its
// entries leave the return of the period they are dated in.
func (s *Service) FileCorrection(ctx context.Context, id string) (Detail, error) {
	var out Detail
	err := s.run(ctx, "fileVATCorrection", func(ctx context.Context) error {
		d, _, err := s.detail(ctx, id)
		if err != nil {
			return err
		}
		if d.Period.Filed == nil {
			return vatreturn.ErrNotFiled
		}
		if d.Correction == nil {
			return vatreturn.ErrNothingToCorrect
		}
		f := vatreturn.Filing{FiledAt: s.d.Now().UTC(), FiledBy: tenant.UserIDFromContext(ctx), Boxes: d.Correction.Boxes}
		cid, err := s.d.Store.AddCorrection(ctx, id, f, d.Correction.entryIDs)
		if err != nil {
			return err
		}
		if out, _, err = s.detail(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.VATCorrectionFiled, cid, eventrecord.Data{
			"vat_period_id": id, "entries": d.Correction.Entries, "payable_euros": d.Correction.Boxes.Payable()})
	})
	return out, err
}

// BoxLines lists the journal lines counted in box b of period id's
// return, or with correction set, of its pending correction.
func (s *Service) BoxLines(ctx context.Context, id string, b vatreturn.Box, correction bool) ([]vatreturn.Line, error) {
	var out []vatreturn.Line
	err := s.run(ctx, "vatReturnBoxLines", func(ctx context.Context) error {
		ps, err := s.d.Store.Periods(ctx)
		if err != nil {
			return err
		}
		p, err := find(ps, id)
		if err != nil {
			return err
		}
		out, err = s.d.Store.Lines(ctx, p, correction, b)
		return err
	})
	return out, err
}

// WithVATChecks shows the shop's VIES answers on the EU sales listing.
func (s *Service) WithVATChecks(c lookups.VATCheckRepository) *Service {
	s.d.Checks = c
	return s
}

// ICPListing is the EU sales listing of a period.
type ICPListing struct {
	Period  vatreturn.Period
	Lines   []vatreturn.ICPLine
	Missing []vatreturn.ICPMissing
	// Checks are the VIES answers kept for the lines' VAT numbers, by
	// number; a number never checked is not in it.
	Checks map[string]lookups.VATCheck
}

// ICP is period id's EU sales listing.
func (s *Service) ICP(ctx context.Context, id string) (ICPListing, error) {
	var out ICPListing
	err := s.run(ctx, "icpListing", func(ctx context.Context) error {
		ps, err := s.d.Store.Periods(ctx)
		if err != nil {
			return err
		}
		if out.Period, err = find(ps, id); err != nil {
			return err
		}
		rows, err := s.d.Store.ICPRows(ctx, out.Period.Start, out.Period.End)
		if err != nil {
			return err
		}
		out.Lines, out.Missing = vatreturn.ICP(rows)
		out.Checks = map[string]lookups.VATCheck{}
		if s.d.Checks == nil || len(out.Lines) == 0 {
			return nil
		}
		numbers := make([]string, len(out.Lines))
		for i, l := range out.Lines {
			numbers[i] = l.VATNumber
		}
		out.Checks, err = s.d.Checks.Checks(ctx, numbers)
		return err
	})
	return out, err
}

func (s *Service) home(ctx context.Context) (string, error) {
	p, err := s.d.Profile.Get(ctx)
	if err != nil {
		return "", err
	}
	if p != nil {
		if c := strings.ToUpper(strings.TrimSpace(p.Address.Country)); c != "" {
			return c, nil
		}
	}
	return "NL", nil
}

// thresholds are this year's and last year's EU distance sales.
func (s *Service) thresholds(ctx context.Context, home string) (vatreturn.Threshold, vatreturn.Threshold, error) {
	y := s.today().Year()
	var out [2]vatreturn.Threshold
	for i, year := range []int{y, y - 1} {
		from := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		sales, err := s.d.OSS.DistanceSales(ctx, home, vat.EUCountries(), from, from.AddDate(1, 0, -1))
		if err != nil {
			return vatreturn.Threshold{}, vatreturn.Threshold{}, err
		}
		out[i] = vatreturn.ThresholdOf(year, sales)
	}
	return out[0], out[1], nil
}

// OSSFor tells invoicing, inside the caller's transaction, the shop's
// own country and whether its sales to consumers elsewhere in the EU are
// charged at their country's rate.
func (s *Service) OSSFor(ctx context.Context) (home string, active bool, err error) {
	if home, err = s.home(ctx); err != nil {
		return "", false, err
	}
	registered, err := s.d.OSS.OSSRegistered(ctx)
	if err != nil {
		return "", false, err
	}
	if registered {
		return home, true, nil
	}
	this, last, err := s.thresholds(ctx, home)
	if err != nil {
		return "", false, err
	}
	return home, vatreturn.OSSActive(false, this, last), nil
}

// OSSQuarter is a quarter's OSS return: as filed, or as the journal has
// it now.
type OSSQuarter struct {
	Start time.Time
	End   time.Time
	Lines []vatreturn.OSSLine
	Filed *vatreturn.OSSFiling
	// Over says the quarter has ended.
	Over bool
}

// OSSOverview is the shop's one-stop-shop state.
type OSSOverview struct {
	Home       string
	Registered bool
	Active     bool
	ThisYear   vatreturn.Threshold
	LastYear   vatreturn.Threshold
	// Rates are the OSS codes, one per EU country and rate.
	Rates    []vat.Code
	Quarters []OSSQuarter
}

// ossQuarters is how many quarters back the overview shows.
const ossQuarters = 8

// ensureCodes adds the OSS codes a shop lacks.
func (s *Service) ensureCodes(ctx context.Context, home string) ([]vat.Code, error) {
	codes, err := s.d.Codes.List(ctx)
	if err != nil {
		return nil, err
	}
	if !vat.IsEU(home) {
		return codes, nil
	}
	missing := vat.MissingOSS(home, codes)
	if len(missing) == 0 {
		return codes, nil
	}
	tid := tenant.IDFromContext(ctx)
	for i := range missing {
		missing[i].TenantID = tid
	}
	if err := s.d.Codes.CreateAll(ctx, missing); err != nil {
		return nil, err
	}
	if s.d.Revenue != nil {
		if err := s.d.Revenue.Link(ctx); err != nil {
			return nil, err
		}
	}
	return s.d.Codes.List(ctx)
}

//events:none OSS codes a shop lacks are added as it opens its OSS overview, like the seed
func (s *Service) ossOverview(ctx context.Context) (OSSOverview, error) {
	var out OSSOverview
	var err error
	if out.Home, err = s.home(ctx); err != nil {
		return out, err
	}
	codes, err := s.ensureCodes(ctx, out.Home)
	if err != nil {
		return out, err
	}
	for _, c := range codes {
		if c.Country != "" && c.Active {
			out.Rates = append(out.Rates, c)
		}
	}
	if out.Registered, err = s.d.OSS.OSSRegistered(ctx); err != nil {
		return out, err
	}
	if out.ThisYear, out.LastYear, err = s.thresholds(ctx, out.Home); err != nil {
		return out, err
	}
	out.Active = vatreturn.OSSActive(out.Registered, out.ThisYear, out.LastYear)
	filings, err := s.d.OSS.OSSFilings(ctx)
	if err != nil {
		return out, err
	}
	filed := map[time.Time]vatreturn.OSSFiling{}
	for _, f := range filings {
		filed[f.Start] = f
	}
	start, _ := vatreturn.Quarter(s.today())
	for i := 0; i < ossQuarters; i++ {
		qs, qe := vatreturn.Quarter(start.AddDate(0, -3*i, 0))
		q := OSSQuarter{Start: qs, End: qe, Over: s.today().After(qe)}
		if f, ok := filed[qs]; ok {
			f := f
			q.Filed, q.Lines = &f, f.Lines
		} else {
			rows, err := s.d.OSS.OSSRows(ctx, qs, qe)
			if err != nil {
				return out, err
			}
			q.Lines = vatreturn.OSS(rows)
		}
		if q.Lines == nil {
			q.Lines = []vatreturn.OSSLine{}
		}
		out.Quarters = append(out.Quarters, q)
	}
	return out, nil
}

// OSS is the shop's one-stop-shop overview.
func (s *Service) OSS(ctx context.Context) (OSSOverview, error) {
	var out OSSOverview
	err := s.run(ctx, "ossOverview", func(ctx context.Context) error {
		var err error
		out, err = s.ossOverview(ctx)
		return err
	})
	return out, err
}

// SetOSSRegistered records whether the shop is registered for OSS.
func (s *Service) SetOSSRegistered(ctx context.Context, on bool) (OSSOverview, error) {
	var out OSSOverview
	err := s.run(ctx, "setOSSRegistered", func(ctx context.Context) error {
		was, err := s.d.OSS.OSSRegistered(ctx)
		if err != nil {
			return err
		}
		if err := s.d.OSS.SetOSSRegistered(ctx, on); err != nil {
			return err
		}
		if out, err = s.ossOverview(ctx); err != nil {
			return err
		}
		if was == on {
			return nil
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.OSSSettingsChanged, tenant.IDFromContext(ctx), eventrecord.Data{"registered": on})
	})
	return out, err
}

// SetOSSRate changes an EU country's rate on OSS code id.
func (s *Service) SetOSSRate(ctx context.Context, id string, rate int) (vat.Code, error) {
	if rate < 0 || rate > 10000 {
		return vat.Code{}, vat.ErrInvalidRate
	}
	var out vat.Code
	err := s.run(ctx, "setOSSRate", func(ctx context.Context) error {
		var err error
		if out, err = s.d.Codes.SetRate(ctx, id, rate); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.OSSSettingsChanged, tenant.IDFromContext(ctx),
			eventrecord.Data{"country": out.Country, "rate_basis_points": rate})
	})
	return out, err
}

// FileOSS marks the OSS return of the quarter starting on start filed,
// as the journal has it now.
func (s *Service) FileOSS(ctx context.Context, start time.Time) (OSSQuarter, error) {
	qs, qe, err := vatreturn.ParseQuarter(start)
	if err != nil {
		return OSSQuarter{}, err
	}
	if !s.today().After(qe) {
		return OSSQuarter{}, vatreturn.ErrOSSNotOver
	}
	var out OSSQuarter
	err = s.run(ctx, "fileOSSReturn", func(ctx context.Context) error {
		rows, err := s.d.OSS.OSSRows(ctx, qs, qe)
		if err != nil {
			return err
		}
		f := vatreturn.OSSFiling{Start: qs, End: qe, FiledAt: s.d.Now().UTC(), FiledBy: tenant.UserIDFromContext(ctx), Lines: vatreturn.OSS(rows)}
		if err := s.d.OSS.FileOSS(ctx, f); err != nil {
			return err
		}
		out = OSSQuarter{Start: qs, End: qe, Lines: f.Lines, Filed: &f, Over: true}
		var total int64
		for _, l := range f.Lines {
			total += l.VATMinor
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.OSSReturnFiled, tenant.IDFromContext(ctx), eventrecord.Data{
			"start_date": qs.Format(time.DateOnly), "end_date": qe.Format(time.DateOnly), "countries": len(f.Lines), "vat_minor_units": total})
	})
	return out, err
}
