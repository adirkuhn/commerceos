package vatreturn

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

// DueReturn is the VAT return the shop should look at now, with when it
// has to be filed.
type DueReturn struct {
	Summary
	Deadline time.Time
}

// Due is the return to act on on today (see vatreturn.ToActOn): the
// oldest ended period not yet filed, else the running one; nil while the
// shop has no VAT periods.
func (s *Service) Due(ctx context.Context, today time.Time) (*DueReturn, error) {
	if err := s.layOut(ctx); err != nil {
		return nil, err
	}
	var out *DueReturn
	err := s.run(ctx, "vatDue", func(ctx context.Context) error {
		ps, err := s.d.Store.Periods(ctx)
		if err != nil {
			return err
		}
		p := vatreturn.ToActOn(ps, today)
		if p == nil {
			return nil
		}
		sum, _, err := s.summary(ctx, *p)
		if err != nil {
			return err
		}
		sum.Status = Open
		if p.Filed != nil {
			sum.Status = Filed
		} else if today.After(p.End) {
			sum.Status = Due
		}
		out = &DueReturn{Summary: sum, Deadline: vatreturn.FilingDeadline(p.End)}
		return nil
	})
	return out, err
}

// DueOSSQuarter is the one-stop-shop quarter to act on, with its VAT.
type DueOSSQuarter struct {
	Start, End time.Time
	// Over says the quarter has ended (and is not filed).
	Over     bool
	VATMinor int64
	Deadline time.Time
}

// DueOSS is, for a shop registered for OSS, the last quarter when it
// ended unfiled with sales in it, else the running quarter; nil for a
// shop not registered. It reads only, unlike the OSS overview, which adds
// the OSS VAT codes a shop lacks.
func (s *Service) DueOSS(ctx context.Context, today time.Time) (*DueOSSQuarter, error) {
	var out *DueOSSQuarter
	err := s.run(ctx, "ossDue", func(ctx context.Context) error {
		registered, err := s.d.OSS.OSSRegistered(ctx)
		if err != nil || !registered {
			return err
		}
		filings, err := s.d.OSS.OSSFilings(ctx)
		if err != nil {
			return err
		}
		filed := map[time.Time]bool{}
		for _, f := range filings {
			filed[f.Start] = true
		}
		current, _ := vatreturn.Quarter(today)
		prevStart, prevEnd := vatreturn.Quarter(current.AddDate(0, -1, 0))
		if !filed[prevStart] {
			q, err := s.ossQuarter(ctx, prevStart, prevEnd, true)
			if err != nil {
				return err
			}
			if q.VATMinor != 0 {
				out = &q
				return nil
			}
		}
		_, end := vatreturn.Quarter(today)
		q, err := s.ossQuarter(ctx, current, end, false)
		out = &q
		return err
	})
	return out, err
}

func (s *Service) ossQuarter(ctx context.Context, start, end time.Time, over bool) (DueOSSQuarter, error) {
	rows, err := s.d.OSS.OSSRows(ctx, start, end)
	if err != nil {
		return DueOSSQuarter{}, err
	}
	q := DueOSSQuarter{Start: start, End: end, Over: over, Deadline: vatreturn.FilingDeadline(end)}
	for _, l := range vatreturn.OSS(rows) {
		q.VATMinor += l.VATMinor
	}
	return q, nil
}
