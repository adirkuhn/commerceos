package mbimport

import (
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

// Moneybird reads at most ten years of bank transactions at a time, and
// only this year's when asked for none.
const (
	syncWindowYears = 10
	syncFirstYear   = 1990
)

// SyncPeriods are the periods (Moneybird's "period" filter) to read every
// bank transaction through, newest first: ten years each, from next year
// back to 1990. A reader stops at the first one that has none.
func SyncPeriods(thisYear int) []string {
	var out []string
	for last := thisYear + 1; last >= syncFirstYear; last -= syncWindowYears {
		first := max(last-syncWindowYears+1, syncFirstYear)
		out = append(out, fmt.Sprintf("%d01..%d12", first, last))
	}
	return out
}

// Liquid funds (RGS "BLim": bank, cash, money on its way) and the accounts
// the books post themselves.
const liquidTaxonomy = "blim"

func booksOwn(a ledger.Account) bool {
	switch a.Role {
	case ledger.RoleDebtors, ledger.RoleCreditors, ledger.RoleVATPayable, ledger.RoleInputVAT,
		ledger.RoleSuspense, ledger.RoleBank, ledger.RoleCash:
		return true
	}
	return false
}

func liquid(a ledger.Account) bool {
	return a.Type == ledger.LiquidAssets || strings.HasPrefix(strings.ToLower(a.Taxonomy), liquidTaxonomy)
}

// PaidElsewhere says a payment Moneybird booked on a without a bank
// transaction is booked on that account here too: money paid from a
// lease or a loan, or a difference written off. Money on its way (a bank,
// cash, "to be classified") waits on the suspense account instead, until
// its bank transaction is matched.
func PaidElsewhere(a ledger.Account) bool { return !liquid(a) && !booksOwn(a) }

// PurchaseLineAccount says a purchase line booked on a in Moneybird is
// booked on it here too: a cost, an asset, a prepayment or a debt. Money
// and the accounts the books post themselves are not a line's to take,
// nor is turnover.
func PurchaseLineAccount(a ledger.Account) bool {
	return !liquid(a) && !booksOwn(a) && a.Type != ledger.Revenue
}

func taxonomy(a LedgerAccount) string {
	if a.Taxonomy == nil {
		return ""
	}
	return a.Taxonomy.Code
}

// AssetAccounts are the accounts Moneybird writes an asset booked on
// assetAccount off on, by the standard chart (RGS): its accumulated
// depreciation sits under it ("BMva<group>Cae" under "BMva<group>..."),
// the cost is the depreciation of its group ("WAfsAmv<group>"). "" for
// one not found.
func AssetAccounts(accounts []LedgerAccount, assetAccount ID) (depreciation, expense ID) {
	var asset *LedgerAccount
	for i := range accounts {
		if accounts[i].ID == assetAccount {
			asset = &accounts[i]
		}
	}
	if asset == nil {
		return "", ""
	}
	code := taxonomy(*asset)
	group := ""
	if len(code) >= 7 && strings.HasPrefix(code, "BMva") {
		group = code[4:7]
	}
	for _, a := range accounts {
		switch {
		case depreciation == "" && Ref(a.ParentID) == asset.ID && a.AccountType == asset.AccountType:
			depreciation = a.ID
		case expense == "" && group != "" && strings.EqualFold(taxonomy(a), "WAfsAmv"+group):
			expense = a.ID
		}
	}
	return depreciation, expense
}

// ProratesFirstMonth says Moneybird wrote off only part of the month the
// asset was bought in (the days from the purchase on): its first month of
// depreciation is less than the plan's monthly amount. False until a month
// is written off.
func (a Asset) ProratesFirstMonth() bool {
	if a.Plan == nil {
		return false
	}
	monthly, err := Minor(a.Plan.MonthlyDepreciation)
	if err != nil || monthly == 0 {
		return false
	}
	for _, c := range a.ValueChanges {
		if c.Type != "linear" {
			continue
		}
		amount, err := Minor(c.Amount)
		if err != nil {
			return false
		}
		if amount < 0 {
			amount = -amount
		}
		return amount < monthly && strings.HasPrefix(c.Date, a.PurchaseDate[:min(7, len(a.PurchaseDate))])
	}
	return false
}

// SourceDetailID is the purchase line the asset was bought with; "" when
// none or several.
func (a Asset) SourceDetailID() ID {
	if len(a.Sources) != 1 {
		return ""
	}
	return a.Sources[0].DetailID
}
