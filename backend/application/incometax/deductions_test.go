package incometax_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincometax "github.com/adirkuhn/commerceos/application/incometax"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
)

func TestIncomeTax_deductionsFromTheAppsFiguresAndTheAssetsBought(t *testing.T) {
	w := newWorld(t)
	w.books.moves = nil
	w.assets.list = []assets.Asset{
		{ID: "laptop", Name: "Laptop", PurchaseDate: date("2025-03-01"), Cost: 200000},
		{ID: "racks", Name: "Racks", PurchaseDate: date("2025-09-01"), Cost: 300000},
		{ID: "mouse", Name: "Mouse", PurchaseDate: date("2025-09-01"), Cost: 4000},   // below 450
		{ID: "old", Name: "Old van", PurchaseDate: date("2024-12-31"), Cost: 900000}, // the year before
	}
	w.sets.facts["a"] = incometax.Facts{MeetsHours: true}

	r, err := w.svc.IncomeTax(ctx(), "y25")
	require.NoError(t, err)
	assert.Equal(t, appincometax.ParamsBuiltIn, r.ParamsSource)
	assert.Equal(t, 2025, r.Params.Year)
	require.Len(t, r.KIA.Assets, 3, "only the year's assets")
	assert.Equal(t, int64(500000), r.KIA.EligibleMinor)
	assert.Equal(t, int64(140000), r.KIA.DeductionMinor) // 28% of 5,000

	a, b := r.Partners[0], r.Partners[1]
	assert.Equal(t, incometax.Facts{MeetsHours: true}, a.Facts)
	assert.Equal(t, int64(70000), a.Deductions.KIAMinor, "half the KIA, by the split's shares")
	assert.Equal(t, int64(70000), b.Deductions.KIAMinor)
	assert.Equal(t, int64(-10000), a.Deductions.ProfitMinor, "60,000 less 70,000 KIA")
	assert.Equal(t, int64(0), a.Deductions.SelfEmployedMinor)
	assert.True(t, b.Deductions.HoursNotMet)
}

func TestIncomeTax_aYearItDoesNotKnowIsEstimated(t *testing.T) {
	w := newWorld(t)
	w.splits.split.Year = periods.Year{ID: "y30", Start: date("2030-01-01"), End: date("2030-12-31")}
	r, err := w.svc.IncomeTax(ctx(), "y30")
	require.NoError(t, err)
	assert.Equal(t, appincometax.ParamsEstimated, r.ParamsSource)
	assert.Equal(t, 2030, r.Params.Year)
}

func TestIncomeTax_aSoleOwnerTakesTheWholeKIA(t *testing.T) {
	w := newWorld(t)
	w.splits.split.Partners = []owners.Partner{anna}
	w.splits.split.Split = owners.Split{}
	w.assets.list = []assets.Asset{{ID: "laptop", PurchaseDate: date("2025-03-01"), Cost: 500000}}
	r, err := w.svc.IncomeTax(ctx(), "y25")
	require.NoError(t, err)
	assert.Equal(t, int64(140000), r.Partners[0].Deductions.KIAMinor)
}

func TestSetParams(t *testing.T) {
	w := newWorld(t)
	p, _ := incometax.BuiltIn(2025)
	p.SelfEmployedMinor = 100000
	r, err := w.svc.SetParams(ctx(), "y25", &p)
	require.NoError(t, err)
	assert.Equal(t, appincometax.ParamsShop, r.ParamsSource)
	assert.Equal(t, int64(100000), r.Params.SelfEmployedMinor)
	assert.Equal(t, 2025, r.Params.Year, "the year is the year's, whatever was sent")
	assert.Equal(t, []string{"bookkeeping.income_tax_params.set"}, w.out.subjects)

	r, err = w.svc.SetParams(ctx(), "y25", nil)
	require.NoError(t, err)
	assert.Equal(t, appincometax.ParamsBuiltIn, r.ParamsSource)

	p.SMEExemptionBasisPoints = 20000
	_, err = w.svc.SetParams(ctx(), "y25", &p)
	assert.ErrorIs(t, err, incometax.ErrParams)
}

func TestSetKIAExcluded(t *testing.T) {
	w := newWorld(t)
	w.assets.list = []assets.Asset{{ID: "car", PurchaseDate: date("2025-03-01"), Cost: 2000000}, {ID: "old", PurchaseDate: date("2024-03-01"), Cost: 1}}
	r, err := w.svc.SetKIAExcluded(ctx(), "y25", []string{"car", "car"})
	require.NoError(t, err)
	assert.Equal(t, []string{"car"}, w.sets.year.KIAExcluded)
	assert.Equal(t, incometax.NotCountedExcluded, r.KIA.Assets[0].NotCounted)
	assert.Equal(t, int64(0), r.KIA.DeductionMinor)
	assert.Equal(t, []string{"bookkeeping.income_tax_kia.set"}, w.out.subjects)

	_, err = w.svc.SetKIAExcluded(ctx(), "y25", []string{"old"})
	assert.ErrorIs(t, err, incometax.ErrKIAAssetNotOfYear)
}

func TestSetFacts(t *testing.T) {
	w := newWorld(t)
	r, err := w.svc.SetFacts(ctx(), "y25", "b", incometax.Facts{MeetsHours: true, Starter: true})
	require.NoError(t, err)
	assert.Equal(t, int64(212300), r.Partners[1].Deductions.StarterMinor)
	assert.Equal(t, []string{"bookkeeping.income_tax_partner_year.set"}, w.out.subjects)

	_, err = w.svc.SetFacts(ctx(), "y25", "zed", incometax.Facts{})
	assert.ErrorIs(t, err, owners.ErrPartnerNotFound)

	w = newWorld(t)
	w.sets.err = errors.New("db down")
	_, err = w.svc.SetFacts(ctx(), "y25", "a", incometax.Facts{})
	assert.ErrorContains(t, err, "db down")
	assert.Empty(t, w.out.subjects)
}

// A VOF whose split is not set yet: the page says so (split_problem), and
// the KIA is not lost meanwhile -- equal parts until the shares are set.
func TestIncomeTax_KIAInEqualPartsWhileTheSplitIsNotSet(t *testing.T) {
	w := newWorld(t)
	w.splits.split.Split = owners.Split{}
	w.splits.split.Problem = owners.ErrSplitMissing
	w.assets.list = []assets.Asset{{ID: "laptop", PurchaseDate: date("2025-03-01"), Cost: 500001}}
	r, err := w.svc.IncomeTax(ctx(), "y25")
	require.NoError(t, err)
	assert.Equal(t, int64(140000), r.KIA.DeductionMinor)
	assert.Equal(t, int64(70000), r.Partners[0].Deductions.KIAMinor)
	assert.Equal(t, int64(70000), r.Partners[1].Deductions.KIAMinor)
}
