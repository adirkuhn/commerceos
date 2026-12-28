package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A year's own tax figures, the assets left out of the KIA and what each
// partner says about their year (migration 20261231500000), kept by
// IncomeTaxRepo with the corrections.

// paramsJSON is incometax.Params as income_tax_years.params keeps it.
type paramsJSON struct {
	SelfEmployedMinor       int64    `json:"self_employed_minor"`
	StarterMinor            int64    `json:"starter_minor"`
	SMEExemptionBasisPoints int      `json:"sme_exemption_basis_points"`
	HoursCriterion          int      `json:"hours_criterion"`
	KIAMinAssetMinor        int64    `json:"kia_min_asset_minor"`
	KIAFloorMinor           int64    `json:"kia_floor_minor"`
	KIARateBasisPoints      int      `json:"kia_rate_basis_points"`
	KIARateToMinor          int64    `json:"kia_rate_to_minor"`
	KIAFixedMinor           int64    `json:"kia_fixed_minor"`
	KIAFixedToMinor         int64    `json:"kia_fixed_to_minor"`
	KIAPhaseOutBasisPoints  int      `json:"kia_phase_out_basis_points"`
	KIAEndMinor             int64    `json:"kia_end_minor"`
	Sources                 []string `json:"sources,omitempty"`
}

func toParamsJSON(p incometax.Params) paramsJSON {
	k := p.KIA
	return paramsJSON{SelfEmployedMinor: p.SelfEmployedMinor, StarterMinor: p.StarterMinor, SMEExemptionBasisPoints: p.SMEExemptionBasisPoints,
		HoursCriterion: p.HoursCriterion, KIAMinAssetMinor: p.KIAMinAssetMinor, KIAFloorMinor: k.FloorMinor, KIARateBasisPoints: k.RateBasisPoints,
		KIARateToMinor: k.RateToMinor, KIAFixedMinor: k.FixedMinor, KIAFixedToMinor: k.FixedToMinor, KIAPhaseOutBasisPoints: k.PhaseOutBasisPoints,
		KIAEndMinor: k.EndMinor, Sources: p.Sources}
}

func (j paramsJSON) params() incometax.Params {
	return incometax.Params{SelfEmployedMinor: j.SelfEmployedMinor, StarterMinor: j.StarterMinor, SMEExemptionBasisPoints: j.SMEExemptionBasisPoints,
		HoursCriterion: j.HoursCriterion, KIAMinAssetMinor: j.KIAMinAssetMinor, Sources: j.Sources,
		KIA: incometax.KIATable{FloorMinor: j.KIAFloorMinor, RateBasisPoints: j.KIARateBasisPoints, RateToMinor: j.KIARateToMinor,
			FixedMinor: j.KIAFixedMinor, FixedToMinor: j.KIAFixedToMinor, PhaseOutBasisPoints: j.KIAPhaseOutBasisPoints, EndMinor: j.KIAEndMinor}}
}

type yearRow struct {
	Params      []byte
	KIAExcluded string `gorm:"column:kia_excluded"`
}

// YearSettings are a year's own figures (nil: none) and the assets left
// out of its KIA.
func (r *IncomeTaxRepo) YearSettings(ctx context.Context, yearID string) (incometax.YearSettings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return incometax.YearSettings{}, err
	}
	var rows []yearRow
	if err := tx.Raw(`SELECT params, array_to_string(kia_excluded, ',') AS kia_excluded FROM income_tax_years WHERE financial_year_id::text = ?`, yearID).
		Scan(&rows).Error; err != nil {
		return incometax.YearSettings{}, fmt.Errorf("incomeTaxRepo.YearSettings: %w", err)
	}
	out := incometax.YearSettings{}
	if len(rows) == 0 {
		return out, nil
	}
	if rows[0].KIAExcluded != "" {
		out.KIAExcluded = strings.Split(rows[0].KIAExcluded, ",")
	}
	if len(rows[0].Params) > 0 {
		var j paramsJSON
		if err := json.Unmarshal(rows[0].Params, &j); err != nil {
			return incometax.YearSettings{}, fmt.Errorf("incomeTaxRepo.YearSettings: %w", err)
		}
		p := j.params()
		out.Params = &p
	}
	return out, nil
}

// SetParams keeps a year's own figures; nil goes back to the app's.
func (r *IncomeTaxRepo) SetParams(ctx context.Context, yearID string, p *incometax.Params) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var raw any
	if p != nil {
		b, err := json.Marshal(toParamsJSON(*p))
		if err != nil {
			return fmt.Errorf("incomeTaxRepo.SetParams: %w", err)
		}
		raw = string(b)
	}
	if err := tx.Exec(`INSERT INTO income_tax_years (tenant_id, financial_year_id, params) VALUES (?, ?, ?::jsonb)
		ON CONFLICT (financial_year_id) DO UPDATE SET params = EXCLUDED.params`, tenant.IDFromContext(ctx), yearID, raw).Error; err != nil {
		return fmt.Errorf("incomeTaxRepo.SetParams: %w", err)
	}
	return nil
}

// SetKIAExcluded replaces the assets left out of a year's KIA.
func (r *IncomeTaxRepo) SetKIAExcluded(ctx context.Context, yearID string, assetIDs []string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO income_tax_years (tenant_id, financial_year_id, kia_excluded) VALUES (?, ?, string_to_array(?, ',')::uuid[])
		ON CONFLICT (financial_year_id) DO UPDATE SET kia_excluded = EXCLUDED.kia_excluded`,
		tenant.IDFromContext(ctx), yearID, strings.Join(assetIDs, ",")).Error; err != nil {
		return fmt.Errorf("incomeTaxRepo.SetKIAExcluded: %w", err)
	}
	return nil
}

type factsRow struct {
	PartnerID  string
	MeetsHours bool
	Starter    bool
}

// Facts are what each partner said about a year, by partner id.
func (r *IncomeTaxRepo) Facts(ctx context.Context, yearID string) (map[string]incometax.Facts, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []factsRow
	if err := tx.Raw(`SELECT partner_id::text AS partner_id, meets_hours, starter FROM income_tax_partner_years
		WHERE financial_year_id::text = ?`, yearID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomeTaxRepo.Facts: %w", err)
	}
	out := map[string]incometax.Facts{}
	for _, row := range rows {
		out[row.PartnerID] = incometax.Facts{MeetsHours: row.MeetsHours, Starter: row.Starter}
	}
	return out, nil
}

// SetFacts keeps what a partner says about a year.
func (r *IncomeTaxRepo) SetFacts(ctx context.Context, yearID, partnerID string, f incometax.Facts) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO income_tax_partner_years (tenant_id, financial_year_id, partner_id, meets_hours, starter) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (financial_year_id, partner_id) DO UPDATE SET meets_hours = EXCLUDED.meets_hours, starter = EXCLUDED.starter`,
		tenant.IDFromContext(ctx), yearID, partnerID, f.MeetsHours, f.Starter).Error; err != nil {
		return fmt.Errorf("incomeTaxRepo.SetFacts: %w", err)
	}
	return nil
}
