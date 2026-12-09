package posting

import (
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/journal"
)

// The postings of fixed assets.
const (
	// FixedAsset moves an asset made from a purchase line from that
	// line's expense account to the asset account; its source id is the
	// asset.
	FixedAsset SourceType = "fixed_asset"
	// AssetDepreciation is one month written off one asset; its source id
	// is that month's record (fixed_asset_months).
	AssetDepreciation SourceType = "asset_depreciation"
	// AssetDisposal takes a sold or scrapped asset off the books; its
	// source id is the asset.
	AssetDisposal SourceType = "asset_disposal"
)

var assetTexts = map[string]map[string]string{
	"buy": {"en": "Capitalised %s", "nl": "Activering %s", "pt-BR": "Imobilização %s"},
	"dep": {"en": "Depreciation %s %s", "nl": "Afschrijving %s %s", "pt-BR": "Depreciação %s %s"},
	"out": {"en": "Disposal %s %s", "nl": "Desinvestering %s %s", "pt-BR": "Baixa %s %s"},
}

// assetText describes an asset's entry in the shop's language: the
// purchase by name, a month as mm-yyyy, a disposal by its day.
func assetText(kind string, a assets.Asset, at time.Time, language string) string {
	f, ok := assetTexts[kind][language]
	if !ok {
		f = assetTexts[kind]["en"]
	}
	switch kind {
	case "buy":
		return fmt.Sprintf(f, a.Name)
	case "dep":
		return fmt.Sprintf(f, a.Name, at.Format("01-2006"))
	}
	return fmt.Sprintf(f, a.Name, at.Format("02-01-2006"))
}

// ForAssetPurchase moves an asset's cost off the purchase line's expense
// account (from) onto the asset account, on the purchase date. The
// purchase itself -- creditors and VAT -- stays as the document posted it.
func ForAssetPurchase(a assets.Asset, from, language string) *Plan {
	return finish(a.PurchaseDate, assetText("buy", a, a.PurchaseDate, language), []journal.Line{
		{AccountID: a.AssetAccountID, AmountMinor: a.Cost},
		{AccountID: from, AmountMinor: -a.Cost},
	})
}

// ForDepreciation writes one month of the asset off, on its last day.
func ForDepreciation(a assets.Asset, m assets.Month, language string) *Plan {
	return finish(m.End(), assetText("dep", a, m.Month, language), []journal.Line{
		{AccountID: a.ExpenseAccountID, AmountMinor: m.Amount},
		{AccountID: a.DepreciationAccountID, AmountMinor: -m.Amount},
	})
}

// ForDisposal takes the asset off the books on the day it went: its cost
// and what was written off cancel, the proceeds land on their account and
// the difference is the gain or loss on resultAccount.
func ForDisposal(a assets.Asset, d assets.Disposal, resultAccount, language string) (*Plan, error) {
	proceeds := ""
	if a.ProceedsAccountID != nil {
		proceeds = *a.ProceedsAccountID
	}
	if d.Result != 0 && resultAccount == "" {
		return nil, ErrRoleMissing
	}
	return finish(d.On, assetText("out", a, d.On, language), []journal.Line{
		{AccountID: a.DepreciationAccountID, AmountMinor: d.Accumulated},
		{AccountID: proceeds, AmountMinor: d.Proceeds},
		{AccountID: resultAccount, AmountMinor: -d.Result},
		{AccountID: a.AssetAccountID, AmountMinor: -a.Cost},
	}), nil
}
