package incometax

import (
	"context"
	"fmt"
	"slices"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Settings keeps what a shop says about a year's deductions.
type Settings interface {
	YearSettings(ctx context.Context, yearID string) (incometax.YearSettings, error)
	// SetParams keeps the year's own figures; nil goes back to the app's.
	SetParams(ctx context.Context, yearID string, p *incometax.Params) error
	SetKIAExcluded(ctx context.Context, yearID string, assetIDs []string) error
	// Facts are what each partner said about the year, by partner id.
	Facts(ctx context.Context, yearID string) (map[string]incometax.Facts, error)
	SetFacts(ctx context.Context, yearID, partnerID string, f incometax.Facts) error
}

// Assets are the shop's fixed assets (assets.Repository).
type Assets interface {
	List(ctx context.Context, f assets.Filter) ([]assets.Asset, error)
}

// ParamsSource says where a year's tax figures come from.
type ParamsSource string

const (
	// ParamsBuiltIn: the app knows the year's figures.
	ParamsBuiltIn ParamsSource = "built_in"
	// ParamsEstimated: the app does not know the year; the figures are
	// those of the nearest year it knows, to check.
	ParamsEstimated ParamsSource = "estimated"
	// ParamsShop: the shop set the year's own.
	ParamsShop ParamsSource = "shop"
)

// SetParams sets a year's own tax figures, or with nil goes back to the
// app's; a closed year too.
func (s *Service) SetParams(ctx context.Context, yearID string, p *incometax.Params) (Report, error) {
	return s.change(ctx, yearID, "setParams", func(ctx context.Context, split appowners.YearSplit) error {
		if p != nil {
			own := *p
			own.Year = taxYear(split)
			if err := own.Check(); err != nil {
				return err
			}
			p = &own
		}
		if err := s.d.Settings.SetParams(ctx, split.Year.ID, p); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.IncomeTaxParamsSet, split.Year.ID, eventrecord.Data{"year": taxYear(split), "own": p != nil})
	})
}

// SetKIAExcluded sets which of the assets bought in a year are left out
// of its KIA.
func (s *Service) SetKIAExcluded(ctx context.Context, yearID string, assetIDs []string) (Report, error) {
	return s.change(ctx, yearID, "setKIAExcluded", func(ctx context.Context, split appowners.YearSplit) error {
		bought, err := s.investments(ctx, split)
		if err != nil {
			return err
		}
		ids := slices.Compact(slices.Sorted(slices.Values(assetIDs)))
		for _, id := range ids {
			if !slices.ContainsFunc(bought, func(i incometax.Investment) bool { return i.AssetID == id }) {
				return incometax.ErrKIAAssetNotOfYear
			}
		}
		if err := s.d.Settings.SetKIAExcluded(ctx, split.Year.ID, ids); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.IncomeTaxKIASet, split.Year.ID, eventrecord.Data{"excluded": len(ids)})
	})
}

// SetFacts sets what a partner says about a year: the hours criterion
// met, a starter.
func (s *Service) SetFacts(ctx context.Context, yearID, partnerID string, f incometax.Facts) (Report, error) {
	return s.change(ctx, yearID, "setFacts", func(ctx context.Context, split appowners.YearSplit) error {
		if !hasPartner(split.Partners, partnerID) {
			return owners.ErrPartnerNotFound
		}
		if err := s.d.Settings.SetFacts(ctx, split.Year.ID, partnerID, f); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.IncomeTaxPartnerYearSet, split.Year.ID, eventrecord.Data{
			"partner_id": partnerID, "meets_hours": f.MeetsHours, "starter": f.Starter,
		})
	})
}

// change runs a change of a year's income-tax page and gives the page.
func (s *Service) change(ctx context.Context, yearID, op string, fn func(context.Context, appowners.YearSplit) error) (Report, error) {
	split, err := s.d.Splits.Split(ctx, yearID)
	if err != nil {
		return Report{}, fmt.Errorf("%s: %w", op, err)
	}
	var out Report
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if err := fn(ctx, split); err != nil {
			return err
		}
		out, err = s.report(ctx, split)
		return err
	})
	if err != nil {
		return Report{}, fmt.Errorf("%s: %w", op, err)
	}
	return out, nil
}

// taxYear is the calendar year a financial year is taxed in: the one it
// starts in.
func taxYear(split appowners.YearSplit) int { return split.Year.Start.Year() }

// investments are the assets bought in the year, at their cost.
func (s *Service) investments(ctx context.Context, split appowners.YearSplit) ([]incometax.Investment, error) {
	list, err := s.d.Assets.List(ctx, assets.Filter{})
	if err != nil {
		return nil, err
	}
	var out []incometax.Investment
	for _, a := range list {
		if !a.PurchaseDate.Before(split.Year.Start) && !a.PurchaseDate.After(split.Year.End) {
			out = append(out, incometax.Investment{AssetID: a.ID, Name: a.Name, CostMinor: a.Cost})
		}
	}
	return out, nil
}

// deductions are the year's figures, its KIA and each partner's facts
// and deductions, for the page.
func (s *Service) deductions(ctx context.Context, split appowners.YearSplit, out *Report) error {
	settings, err := s.d.Settings.YearSettings(ctx, split.Year.ID)
	if err != nil {
		return err
	}
	params, known := incometax.BuiltIn(taxYear(split))
	out.ParamsSource = ParamsBuiltIn
	if !known {
		out.ParamsSource = ParamsEstimated
	}
	if settings.Params != nil {
		params, out.ParamsSource = *settings.Params, ParamsShop
		params.Year = taxYear(split)
	}
	out.Params = params
	bought, err := s.investments(ctx, split)
	if err != nil {
		return err
	}
	excluded := map[string]bool{}
	for _, id := range settings.KIAExcluded {
		excluded[id] = true
	}
	out.KIA = incometax.KIAInvestments(params, bought, excluded)
	facts, err := s.d.Settings.Facts(ctx, split.Year.ID)
	if err != nil {
		return err
	}
	kia := incometax.ShareOf(out.KIA.DeductionMinor, sharesOf(split))
	for i := range out.Partners {
		p := &out.Partners[i]
		p.Facts = facts[p.Partner.ID]
		p.Deductions = incometax.NewDeductions(params, p.ProfitMinor, kia[i], p.Facts)
	}
	return nil
}

// sharesOf is each partner's share (deelgerechtigdheid) of the year's
// split, in the partners' order; a sole owner has it all. While the split
// gives no shares (not set yet), equal parts, so the KIA is not lost: the
// page shows the split's problem meanwhile.
func sharesOf(split appowners.YearSplit) []int {
	out := make([]int, len(split.Partners))
	total := 0
	for i, p := range split.Partners {
		for _, sh := range split.Split.Shares {
			if sh.PartnerID == p.ID {
				out[i] = sh.ShareBasisPoints
				total += sh.ShareBasisPoints
			}
		}
	}
	if total == 0 {
		for i := range out {
			out[i] = 1
		}
	}
	return out
}
