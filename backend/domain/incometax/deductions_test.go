package incometax

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const eur = 100

func TestKIA_theOfficialTables(t *testing.T) {
	y26, _ := BuiltIn(2026)
	y25, _ := BuiltIn(2025)
	cases := []struct {
		name  string
		table KIATable
		total int64
		want  int64
	}{
		{"2026 at the floor", y26.KIA, 2900 * eur, 0},
		{"2026 just above", y26.KIA, 2901 * eur, 81228},                 // 28% of 2,901 = 812.28
		{"2026 top of 28%", y26.KIA, 71683 * eur, 2007124},              // 28% of 71,683 = 20,071.24
		{"2026 fixed", y26.KIA, 100000 * eur, 20072 * eur},              // fixed 20,072
		{"2026 fixed to", y26.KIA, 132746 * eur, 20072 * eur},           //
		{"2026 phasing out", y26.KIA, 200000 * eur, 20072*eur - 508440}, // 7.56% of 67,254 = 5,084.40
		{"2026 phase-out ends", y26.KIA, 398236 * eur, 96},              // 20,072 less 7.56% of 265,490 = 0.96
		{"2026 above", y26.KIA, 398237 * eur, 0},
		{"2025 fixed", y25.KIA, 100000 * eur, 19769 * eur},
		{"2025 phasing out", y25.KIA, 200000 * eur, 19769*eur - 523575}, // 7.56% of 69,256 = 5,235.75 (rounded)
		{"2025 above", y25.KIA, 392231 * eur, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.table.Deduction(c.total)
			assert.GreaterOrEqual(t, got, int64(0))
			assert.Equal(t, c.want, got)
		})
	}
}

func TestBuiltIn_knownYearsAndTheRest(t *testing.T) {
	p, ok := BuiltIn(2026)
	require.True(t, ok)
	assert.Equal(t, int64(1200*eur), p.SelfEmployedMinor)
	assert.Equal(t, int64(2123*eur), p.StarterMinor)
	assert.Equal(t, 1270, p.SMEExemptionBasisPoints)
	assert.Equal(t, 1225, p.HoursCriterion)
	assert.Equal(t, int64(450*eur), p.KIAMinAssetMinor)
	assert.NotEmpty(t, p.Sources)

	p, ok = BuiltIn(2025)
	require.True(t, ok)
	assert.Equal(t, int64(2470*eur), p.SelfEmployedMinor)

	// A year the app does not know starts from the nearest it does.
	p, ok = BuiltIn(2027)
	assert.False(t, ok)
	assert.Equal(t, 2027, p.Year)
	assert.Equal(t, int64(1200*eur), p.SelfEmployedMinor)
	p, _ = BuiltIn(2020)
	assert.Equal(t, int64(2470*eur), p.SelfEmployedMinor)
}

func TestKIAInvestments_countsAssetsOfAtLeastTheMinimum(t *testing.T) {
	p, _ := BuiltIn(2026)
	inv := KIAInvestments(p, []Investment{
		{AssetID: "a", CostMinor: 1500 * eur},
		{AssetID: "b", CostMinor: 449 * eur},  // below 450: not counted
		{AssetID: "c", CostMinor: 2000 * eur}, // excluded by the owner
		{AssetID: "d", CostMinor: 1600 * eur},
	}, map[string]bool{"c": true})
	assert.Equal(t, int64(3100*eur), inv.EligibleMinor)
	assert.Equal(t, int64(86800), inv.DeductionMinor) // 28% of 3,100
	assert.Equal(t, []bool{true, false, false, true}, []bool{inv.Assets[0].Counted, inv.Assets[1].Counted, inv.Assets[2].Counted, inv.Assets[3].Counted})
	assert.Equal(t, NotCountedBelowMinimum, inv.Assets[1].NotCounted)
	assert.Equal(t, NotCountedExcluded, inv.Assets[2].NotCounted)
}

func TestShareOf_splitsToTheCent(t *testing.T) {
	shares := ShareOf(1001, []int{5000, 5000})
	assert.Equal(t, []int64{501, 500}, shares)
	assert.Equal(t, []int64{0, 0}, ShareOf(0, []int{5000, 5000}))
	assert.Equal(t, int64(1000), sum(ShareOf(1000, []int{3333, 3333, 3334})))
}

func sum(xs []int64) (t int64) {
	for _, x := range xs {
		t += x
	}
	return
}

func TestDeductions_theChain(t *testing.T) {
	p, _ := BuiltIn(2026)
	t.Run("hours met, not a starter", func(t *testing.T) {
		d := NewDeductions(p, 50000*eur, 1000*eur, Facts{MeetsHours: true})
		assert.Equal(t, int64(49000*eur), d.ProfitMinor)      // 50,000 less KIA 1,000
		assert.Equal(t, int64(1200*eur), d.SelfEmployedMinor) //
		assert.Equal(t, int64(0), d.StarterMinor)             //
		assert.Equal(t, int64(1200*eur), d.EntrepreneurMinor) //
		assert.Equal(t, int64(607060), d.SMEExemptionMinor)   // 12.70% of 47,800 = 6,070.60
		assert.Equal(t, d.ProfitMinor-d.EntrepreneurMinor-d.SMEExemptionMinor, d.TaxableMinor)
	})
	t.Run("a starter also takes the starter's deduction", func(t *testing.T) {
		d := NewDeductions(p, 50000*eur, 0, Facts{MeetsHours: true, Starter: true})
		assert.Equal(t, int64(2123*eur), d.StarterMinor)
		assert.Equal(t, int64(3323*eur), d.EntrepreneurMinor)
	})
	t.Run("without the hours, only the SME exemption", func(t *testing.T) {
		d := NewDeductions(p, 10000*eur, 0, Facts{Starter: true})
		assert.Equal(t, int64(0), d.EntrepreneurMinor)
		assert.Equal(t, int64(127000), d.SMEExemptionMinor)
		assert.True(t, d.HoursNotMet)
	})
	t.Run("the self-employed deduction is at most the profit, a starter's not", func(t *testing.T) {
		d := NewDeductions(p, 800*eur, 0, Facts{MeetsHours: true})
		assert.Equal(t, int64(800*eur), d.SelfEmployedMinor)
		assert.Equal(t, int64(0), d.SMEExemptionMinor)
		assert.Equal(t, int64(0), d.TaxableMinor)
		assert.True(t, d.SelfEmployedCapped)

		d = NewDeductions(p, 800*eur, 0, Facts{MeetsHours: true, Starter: true})
		assert.Equal(t, int64(1200*eur), d.SelfEmployedMinor)
		assert.False(t, d.SelfEmployedCapped)
	})
	t.Run("a loss: no capped deduction, the exemption lowers the loss", func(t *testing.T) {
		d := NewDeductions(p, -1000*eur, 0, Facts{MeetsHours: true})
		assert.Equal(t, int64(0), d.SelfEmployedMinor)
		assert.Equal(t, int64(-12700), d.SMEExemptionMinor)
		assert.Equal(t, int64(-87300), d.TaxableMinor)
	})
}

func TestCheckParams(t *testing.T) {
	p, _ := BuiltIn(2026)
	require.NoError(t, p.Check())
	bad := p
	bad.SMEExemptionBasisPoints = 10001
	assert.ErrorIs(t, bad.Check(), ErrParams)
	bad = p
	bad.KIA.RateToMinor = bad.KIA.FloorMinor - 1
	assert.ErrorIs(t, bad.Check(), ErrParams)
	bad = p
	bad.SelfEmployedMinor = -1
	assert.ErrorIs(t, bad.Check(), ErrParams)
}
