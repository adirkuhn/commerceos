package posting_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
)

type assetMonth struct {
	asset string
	month time.Time
}

type assetsFake struct {
	byID   map[string]*assets.Asset
	months map[string]assetMonth
	line   struct {
		account string
		booked  bool
	}
}

func (a *assetsFake) Get(_ context.Context, id string) (*assets.Asset, error) {
	if x, ok := a.byID[id]; ok {
		return x, nil
	}
	return nil, assets.ErrNotFound
}

func (a *assetsFake) Month(_ context.Context, id string) (string, time.Time, bool, error) {
	m, ok := a.months[id]
	return m.asset, m.month, ok, nil
}

// DueMonthIDs names each due month "<asset>/<yyyy-mm>".
func (a *assetsFake) DueMonthIDs(_ context.Context, _ string, asOf time.Time) ([]string, error) {
	var out []string
	for id, x := range a.byID {
		for _, m := range x.Due(asOf) {
			mid := id + "/" + m.Month.Format("2006-01")
			a.months[mid] = assetMonth{id, m.Month}
			out = append(out, mid)
		}
	}
	return out, nil
}

func (a *assetsFake) LineAccount(context.Context, assets.FromLine) (string, bool, error) {
	return a.line.account, a.line.booked, nil
}

// setUpAssets is setUp with fixed assets: a till bought 10 January 2026
// for 1,200.00, written off over 12 months from January.
func setUpAssets(t *testing.T) (*fixture, *assetsFake) {
	t.Helper()
	f := setUp(t)
	for _, r := range ledger.AssetRoles() {
		f.chart.accounts = append(f.chart.accounts, ledger.Account{ID: "id-" + string(r), Code: string(r), Role: r})
	}
	fake := &assetsFake{byID: map[string]*assets.Asset{"till": {ID: "till", Name: "Till", AssetAccountID: "id-fixed_assets",
		DepreciationAccountID: "id-accumulated_depreciation", ExpenseAccountID: "id-depreciation",
		PurchaseDate: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), Cost: 120000, LifeMonths: 12,
		StartMonth: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}, months: map[string]assetMonth{}}
	f.svc = postingapp.NewService(postingapp.Deps{
		DB: mockDB(t), Poster: f.books, Entries: f.books, Index: f.index, Chart: f.chart, Setups: f.chart, Settings: shop{},
		Invoices: f.docs, Documents: docReader{f.docs}, Bank: f.docs, Matches: f.docs, Stock: f.stock, Assets: fake, Outbox: f.outbox,
		Now: func() time.Time { return now },
	})
	return f, fake
}

func TestSyncAll_PostsEveryMonthWrittenOffSoFar(t *testing.T) {
	f, _ := setUpAssets(t)

	n, err := f.svc.SyncAll(shopCtx(), false, posting.AssetDepreciation)

	require.NoError(t, err)
	assert.Zero(t, n)
	require.Len(t, f.books.entries, 4, "January to April are over on 6 May")
	e := f.books.entries[0]
	assert.Equal(t, "asset_depreciation", e.Source.Type)
	assert.Equal(t, time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), e.Date)
	assert.Equal(t, "id-depreciation", e.Lines[0].AccountID)
	assert.Equal(t, int64(10000), e.Lines[0].AmountMinor)

	n, err = f.svc.SyncAll(shopCtx(), false, posting.AssetDepreciation)
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Len(t, f.books.entries, 4, "posted once")
}

func TestSync_DisposingBackReversesTheLaterMonths(t *testing.T) {
	f, fake := setUpAssets(t)
	_, err := f.svc.SyncAll(shopCtx(), false, posting.AssetDepreciation)
	require.NoError(t, err)
	f.index.ids[posting.AssetDisposal] = []string{"till"}

	require.NoError(t, fake.byID["till"].Dispose(time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC), 50000, ptr("id-bank"), now))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.AssetDepreciation, "till/2026-03"))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.AssetDisposal, "till"))

	last := f.books.entries[len(f.books.entries)-1]
	assert.Equal(t, "asset_disposal", last.Source.Type)
	assert.Equal(t, time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC), last.Date)
	got := map[string]int64{}
	for _, l := range last.Lines {
		got[l.AccountID] += l.AmountMinor
	}
	// Written off 200.00 of 1,200.00; sold for 500.00: a 500.00 loss.
	assert.Equal(t, map[string]int64{"id-accumulated_depreciation": 20000, "id-bank": 50000, "id-disposal_result": 50000,
		"id-fixed_assets": -120000}, got)
	assert.Equal(t, 6, len(f.books.entries), "four months, March reversed, the disposal")
}

func TestSync_AssetFromAPurchaseLineMovesItsCostOnceBooked(t *testing.T) {
	f, fake := setUpAssets(t)
	fake.byID["till"].From = &assets.FromLine{DocumentID: "doc", Position: 0}

	require.NoError(t, f.svc.Sync(shopCtx(), posting.FixedAsset, "till"))
	assert.Empty(t, f.books.entries, "the purchase is not booked yet")

	fake.line.account, fake.line.booked = "rent", true
	require.NoError(t, f.svc.Sync(shopCtx(), posting.FixedAsset, "till"))
	require.Len(t, f.books.entries, 1)
	e := f.books.entries[0]
	assert.Equal(t, "Capitalised Till", e.Description)
	assert.Equal(t, "id-fixed_assets", e.Lines[0].AccountID)
	assert.Equal(t, int64(120000), e.Lines[0].AmountMinor)
	assert.Equal(t, "rent", e.Lines[1].AccountID)

	delete(fake.byID, "till")
	require.NoError(t, f.svc.Sync(shopCtx(), posting.FixedAsset, "till"))
	assert.Len(t, f.books.entries, 2, "a deleted asset is reversed")
}

func TestSync_DisposalWithoutTheResultAccountIsAProblem(t *testing.T) {
	f, fake := setUpAssets(t)
	var kept []ledger.Account
	for _, a := range f.chart.accounts {
		if a.Role != ledger.RoleDisposalResult {
			kept = append(kept, a)
		}
	}
	f.chart.accounts = kept
	require.NoError(t, fake.byID["till"].Dispose(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 0, nil, now))

	err := f.svc.Sync(shopCtx(), posting.AssetDisposal, "till")

	assert.ErrorIs(t, err, posting.ErrRoleMissing)
	assert.Len(t, f.index.problems, 1)
}

func TestSync_LineBookedOnTheAssetAccountNeedsNoMove(t *testing.T) {
	f, fake := setUpAssets(t)
	fake.byID["till"].From = &assets.FromLine{DocumentID: "doc", Position: 0}
	fake.line.account, fake.line.booked = "id-fixed_assets", true

	require.NoError(t, f.svc.Sync(shopCtx(), posting.FixedAsset, "till"))

	assert.Empty(t, f.books.entries)
}
