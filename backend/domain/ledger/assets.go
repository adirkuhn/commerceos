package ledger

import "github.com/adirkuhn/commerceos/domain/errs"

// The roles of fixed assets. A new asset takes the first three as its
// accounts unless others are picked for it; a disposal books its gain or
// loss on the fourth. A chart set up before gets them when the shop sets
// up its fixed asset accounts.
const (
	// RoleFixedAssets holds what fixed assets cost.
	RoleFixedAssets Role = "fixed_assets"
	// RoleAccumulatedDepreciation holds what is written off them so far.
	RoleAccumulatedDepreciation Role = "accumulated_depreciation"
	// RoleDepreciation takes each month's depreciation as a cost.
	RoleDepreciation Role = "depreciation"
	// RoleDisposalResult takes the gain or loss on selling or scrapping one.
	RoleDisposalResult Role = "disposal_result"
)

var (
	ErrAssetAccountUnknown = errs.New("ASSET_SETUP_ACCOUNT_UNKNOWN", "the account picked for fixed assets is not in the chart")
	ErrAssetAccountTaken   = errs.New("ASSET_SETUP_ACCOUNT_HAS_ROLE", "the account picked for fixed assets already has another use")
)

var assetAccounts = []required{
	{RoleFixedAssets, "BMvaBeiVvp", "0200", text{"Fixed assets at cost", "Inventaris (aanschafwaarde)", "Ativo imobilizado (custo)"}, FixedAssets},
	{RoleAccumulatedDepreciation, "BMvaBeiCae", "0210", text{"Accumulated depreciation", "Cumulatieve afschrijvingen inventaris", "Depreciação acumulada"}, FixedAssets},
	{RoleDepreciation, "WAfsAmvBei", "4800", text{"Depreciation", "Afschrijvingen inventaris", "Depreciação"}, Expenses},
	{RoleDisposalResult, "WAfsRvmBei", "4810", text{"Gain or loss on disposal of assets", "Boekresultaat inventaris", "Ganho ou perda na baixa de ativos"}, Expenses},
}

// AssetRoles lists the fixed asset roles, in the order shown.
func AssetRoles() []Role {
	out := make([]Role, len(assetAccounts))
	for i, r := range assetAccounts {
		out[i] = r.role
	}
	return out
}

// PlanAssetAccounts works out how chart gets the fixed asset roles it
// lacks, the way PlanStockAccounts does for stock.
func PlanAssetAccounts(chart []Account, picks map[Role]string, scheme, language string) (StockSetup, error) {
	return planRoleAccounts(assetAccounts, ErrAssetAccountUnknown, ErrAssetAccountTaken, chart, picks, scheme, language)
}
