package posting_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/posting"
)

func assetVan() assets.Asset {
	return assets.Asset{Name: "Van", AssetAccountID: "asset", DepreciationAccountID: "dep", ExpenseAccountID: "exp",
		PurchaseDate: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), Cost: 1000000, Residual: 100000, LifeMonths: 36,
		StartMonth: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)}
}

func sums(p *posting.Plan) map[string]int64 {
	out := map[string]int64{}
	for _, l := range p.Lines {
		out[l.AccountID] += l.AmountMinor
	}
	return out
}

func TestForAssetPurchase_MovesTheCostOffTheExpense(t *testing.T) {
	p := posting.ForAssetPurchase(assetVan(), "office-costs", "en")
	require.NotNil(t, p)
	assert.Equal(t, time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), p.Date)
	assert.Equal(t, "Capitalised Van", p.Description)
	assert.Equal(t, map[string]int64{"asset": 1000000, "office-costs": -1000000}, sums(p))
}

func TestForDepreciation_OneMonthOnItsLastDay(t *testing.T) {
	a := assetVan()
	m, _ := a.MonthAt(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC))
	p := posting.ForDepreciation(a, m, "nl")
	require.NotNil(t, p)
	assert.Equal(t, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC), p.Date)
	assert.Equal(t, "Afschrijving Van 04-2026", p.Description)
	assert.Equal(t, []journal.Line{{AccountID: "exp", AmountMinor: 25000}, {Position: 1, AccountID: "dep", AmountMinor: -25000}}, p.Lines)
}

func TestForDisposal_GainAndLoss(t *testing.T) {
	a := assetVan()
	bank := "bank"
	require.NoError(t, a.Dispose(time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), 900000, &bank, time.Now()))
	d, _ := a.Disposal()
	p, err := posting.ForDisposal(a, d, "result", "en")
	require.NoError(t, err)
	assert.Equal(t, "Disposal Van 15-10-2026", p.Description)
	assert.Equal(t, map[string]int64{"dep": 150000, "bank": 900000, "result": -50000, "asset": -1000000}, sums(p), "a 500.00 gain is a credit")

	a = assetVan()
	require.NoError(t, a.Dispose(time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), 0, nil, time.Now()))
	d, _ = a.Disposal()
	p, err = posting.ForDisposal(a, d, "result", "en")
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"dep": 150000, "result": 850000, "asset": -1000000}, sums(p), "scrapped: the book value is a loss")

	_, err = posting.ForDisposal(a, d, "", "en")
	assert.ErrorIs(t, err, posting.ErrRoleMissing)
}
