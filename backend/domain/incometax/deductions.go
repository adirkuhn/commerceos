package incometax

import (
	"sort"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// ErrKIAAssetNotOfYear is an asset left out of a year's KIA that was not
// bought in it.
var ErrKIAAssetNotOfYear = errs.New("INCOMETAX_KIA_ASSET_NOT_OF_YEAR", "only an asset bought in the year can be left out of its KIA")

// ErrParams is a year's tax figures that cannot be right.
var ErrParams = errs.New("INCOMETAX_PARAMS_INVALID", "the tax figures are amounts of 0 or more, percentages of at most 100%, and the investment brackets go up")

// KIATable is a year's small-scale investment deduction
// (kleinschaligheidsinvesteringsaftrek) over the year's total investment:
// nothing up to FloorMinor; RateBasisPoints of it up to RateToMinor;
// FixedMinor up to FixedToMinor; FixedMinor less PhaseOutBasisPoints of
// what is above FixedToMinor up to EndMinor; nothing above.
type KIATable struct {
	FloorMinor          int64
	RateBasisPoints     int
	RateToMinor         int64
	FixedMinor          int64
	FixedToMinor        int64
	PhaseOutBasisPoints int
	EndMinor            int64
}

// Deduction is the KIA on a year's total investment.
func (k KIATable) Deduction(totalMinor int64) int64 {
	switch {
	case totalMinor <= k.FloorMinor || totalMinor > k.EndMinor:
		return 0
	case totalMinor <= k.RateToMinor:
		return part(totalMinor, k.RateBasisPoints)
	case totalMinor <= k.FixedToMinor:
		return k.FixedMinor
	default:
		return max(0, k.FixedMinor-part(totalMinor-k.FixedToMinor, k.PhaseOutBasisPoints))
	}
}

// part is basisPoints of minor, to the nearest cent (halves away from 0).
func part(minor int64, basisPoints int) int64 {
	x := minor * int64(basisPoints)
	if x < 0 {
		return -((-x + 5000) / 10000)
	}
	return (x + 5000) / 10000
}

// Params are a year's figures for a partner's deductions. The app knows
// some years (BuiltIn); a shop may set its own for any year.
type Params struct {
	Year int
	// SelfEmployedMinor is the zelfstandigenaftrek.
	SelfEmployedMinor int64
	// StarterMinor is the startersaftrek.
	StarterMinor int64
	// SMEExemptionBasisPoints is the MKB-winstvrijstelling (1270 = 12.70%).
	SMEExemptionBasisPoints int
	// HoursCriterion is the urencriterium: the hours a year the two
	// deductions above ask for.
	HoursCriterion int
	KIA            KIATable
	// KIAMinAssetMinor is what an asset costs at least to count.
	KIAMinAssetMinor int64
	// Sources are where the figures come from.
	Sources []string
}

// Check is nil when p's figures can be right.
func (p Params) Check() error {
	k := p.KIA
	ok := p.SelfEmployedMinor >= 0 && p.StarterMinor >= 0 && p.HoursCriterion >= 0 && p.KIAMinAssetMinor >= 0 &&
		between(p.SMEExemptionBasisPoints) && between(k.RateBasisPoints) && between(k.PhaseOutBasisPoints) &&
		k.FloorMinor >= 0 && k.FixedMinor >= 0 && k.FloorMinor <= k.RateToMinor && k.RateToMinor <= k.FixedToMinor && k.FixedToMinor <= k.EndMinor
	if !ok {
		return ErrParams
	}
	return nil
}

func between(bp int) bool { return bp >= 0 && bp <= 10000 }

const belastingdienst = "https://www.belastingdienst.nl/wps/wcm/connect/bldcontentnl/belastingdienst/zakelijk/winst/inkomstenbelasting/"

// builtIn are the years the app knows, checked on belastingdienst.nl.
var builtIn = map[int]Params{
	2025: {
		Year: 2025, SelfEmployedMinor: 247000, StarterMinor: 212300, SMEExemptionBasisPoints: 1270, HoursCriterion: 1225,
		KIA:              KIATable{FloorMinor: 290000, RateBasisPoints: 2800, RateToMinor: 7060200, FixedMinor: 1976900, FixedToMinor: 13074400, PhaseOutBasisPoints: 756, EndMinor: 39223000},
		KIAMinAssetMinor: 45000,
		Sources: []string{
			belastingdienst + "verandering_inkomstenbelasting_vorige_jaren/veranderingen-inkomstenbelasting-2025/investeringsaftrek-2025/kleinschaligheidsinvesteringsaftrek-2025",
			"https://www.belastingdienst.nl/wps/wcm/connect/fisin/fisin2025/ondernemersaftrek_en_investeringsaftrek",
		},
	},
	2026: {
		Year: 2026, SelfEmployedMinor: 120000, StarterMinor: 212300, SMEExemptionBasisPoints: 1270, HoursCriterion: 1225,
		KIA:              KIATable{FloorMinor: 290000, RateBasisPoints: 2800, RateToMinor: 7168300, FixedMinor: 2007200, FixedToMinor: 13274600, PhaseOutBasisPoints: 756, EndMinor: 39823600},
		KIAMinAssetMinor: 45000,
		Sources: []string{
			belastingdienst + "veranderingen-inkomstenbelasting-2026/investeringsaftrek-2026/kleinschaligheidsinvesteringsaftrek-2026",
		},
	},
}

// BuiltIn are year's figures as the app knows them, and whether it knows
// that year; for another year, the nearest year it knows, to check.
func BuiltIn(year int) (Params, bool) {
	if p, ok := builtIn[year]; ok {
		return p, true
	}
	years := make([]int, 0, len(builtIn))
	for y := range builtIn {
		years = append(years, y)
	}
	sort.Ints(years)
	nearest := years[0]
	for _, y := range years {
		if y <= year {
			nearest = y
		}
	}
	p := builtIn[nearest]
	p.Year = year
	return p, false
}

// Investment is an asset bought in the year, at its cost.
type Investment struct {
	AssetID   string
	Name      string
	CostMinor int64
}

// NotCounted says why an investment does not count for the KIA.
type NotCounted string

const (
	NotCountedBelowMinimum NotCounted = "below_minimum"
	// NotCountedExcluded is one the owner left out: a passenger car,
	// land, a dwelling, an asset mostly let out.
	NotCountedExcluded NotCounted = "excluded"
)

// KIAAsset is an investment and whether it counts.
type KIAAsset struct {
	Investment
	Counted    bool
	NotCounted NotCounted
}

// Investments are the year's investments for the KIA, of the business as
// a whole (a VOF's partners share it).
type Investments struct {
	Assets         []KIAAsset
	EligibleMinor  int64
	DeductionMinor int64
}

// KIAInvestments are the year's investments with the KIA they give:
// those of at least the minimum, less the ones excluded.
func KIAInvestments(p Params, inv []Investment, excluded map[string]bool) Investments {
	out := Investments{Assets: make([]KIAAsset, 0, len(inv))}
	for _, i := range inv {
		a := KIAAsset{Investment: i, Counted: true}
		switch {
		case i.CostMinor < p.KIAMinAssetMinor:
			a.Counted, a.NotCounted = false, NotCountedBelowMinimum
		case excluded[i.AssetID]:
			a.Counted, a.NotCounted = false, NotCountedExcluded
		default:
			out.EligibleMinor += i.CostMinor
		}
		out.Assets = append(out.Assets, a)
	}
	out.DeductionMinor = p.KIA.Deduction(out.EligibleMinor)
	return out
}

// ShareOf splits total over basis-point shares to the cent: largest
// remainder, the first share first on a tie.
func ShareOf(total int64, basisPoints []int) []int64 {
	out := make([]int64, len(basisPoints))
	var whole int64
	for _, bp := range basisPoints {
		whole += int64(bp)
	}
	if whole == 0 || total == 0 {
		return out
	}
	type rest struct {
		i int
		r int64
	}
	rests := make([]rest, len(basisPoints))
	var given int64
	for i, bp := range basisPoints {
		x := total * int64(bp)
		out[i] = x / whole
		given += out[i]
		rests[i] = rest{i, x % whole}
	}
	sort.SliceStable(rests, func(a, b int) bool { return rests[a].r > rests[b].r })
	for k := 0; given < total; k++ {
		out[rests[k%len(rests)].i]++
		given++
	}
	return out
}

// Facts are what a partner says about their year.
type Facts struct {
	// MeetsHours is the urencriterium: at least HoursCriterion hours on
	// the business.
	MeetsHours bool
	// Starter: in the first five years and the starter's deduction taken
	// at most twice before.
	Starter bool
}

// Deductions are a partner's way from their profit share to the taxable
// profit from the business (belastbare winst uit onderneming).
type Deductions struct {
	// ProfitMinor is the profit with the corrections, less the KIA.
	ProfitMinor       int64
	KIAMinor          int64
	SelfEmployedMinor int64
	StarterMinor      int64
	// EntrepreneurMinor is the ondernemersaftrek: the two above.
	EntrepreneurMinor int64
	SMEExemptionMinor int64
	TaxableMinor      int64
	// HoursNotMet: no entrepreneur's deduction for want of the hours.
	HoursNotMet bool
	// SelfEmployedCapped: the deduction was more than the profit; the
	// rest may be carried to the next nine years.
	SelfEmployedCapped bool
}

// NewDeductions works out a partner's deductions from their profit
// (share and corrections) and their part of the KIA.
func NewDeductions(p Params, profitMinor, kiaMinor int64, f Facts) Deductions {
	d := Deductions{KIAMinor: kiaMinor, ProfitMinor: profitMinor - kiaMinor, HoursNotMet: !f.MeetsHours}
	if f.MeetsHours {
		d.SelfEmployedMinor = p.SelfEmployedMinor
		if !f.Starter && d.SelfEmployedMinor > max(0, d.ProfitMinor) {
			d.SelfEmployedMinor, d.SelfEmployedCapped = max(0, d.ProfitMinor), true
		}
		if f.Starter {
			d.StarterMinor = p.StarterMinor
		}
	}
	d.EntrepreneurMinor = d.SelfEmployedMinor + d.StarterMinor
	d.SMEExemptionMinor = part(d.ProfitMinor-d.EntrepreneurMinor, p.SMEExemptionBasisPoints)
	d.TaxableMinor = d.ProfitMinor - d.EntrepreneurMinor - d.SMEExemptionMinor
	return d
}

// YearSettings are what a shop keeps on a year's deductions: its own
// figures (nil: the app's, BuiltIn) and the assets left out of the KIA.
type YearSettings struct {
	Params      *Params
	KIAExcluded []string
}
