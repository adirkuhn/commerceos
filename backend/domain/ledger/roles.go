package ledger

import "github.com/adirkuhn/commerceos/domain/errs"

// RoleGroup says which part of the books a role belongs to.
type RoleGroup string

const (
	// GroupCore roles come with every chart.
	GroupCore RoleGroup = "core"
	// GroupStock roles keep the stock value in the books.
	GroupStock RoleGroup = "stock"
	// GroupAssets roles keep fixed assets and their depreciation.
	GroupAssets RoleGroup = "assets"
)

var (
	ErrRoleUnknown        = errs.New("LEDGER_ROLE_UNKNOWN", "unknown account role")
	ErrRoleAccountUnknown = errs.New("LEDGER_ROLE_ACCOUNT_UNKNOWN", "the account picked is not in the chart of accounts")
	ErrRoleAccountTaken   = errs.New("LEDGER_ROLE_ACCOUNT_HAS_ROLE", "the account picked already has another use")
	ErrRoleAccountType    = errs.New("LEDGER_ROLE_ACCOUNT_TYPE", "this use needs a profit and loss account, or a balance sheet account, and the account picked is the other kind")
	ErrRoleInUse          = errs.New("LEDGER_ROLE_IN_USE", "the account this use has now has entries made by hand or brought in, so it cannot move to another account")
)

// RoleInfo is a role and the group it is shown in.
type RoleInfo struct {
	Role  Role
	Group RoleGroup
}

// profitAndLossRoles take an account on the profit and loss account; the
// other roles a balance sheet account.
var profitAndLossRoles = map[Role]bool{
	RoleSales: true, RoleCostOfSales: true, RoleStockDifferences: true, RolePriceDifferences: true,
	RoleDepreciation: true, RoleDisposalResult: true, RoleExchangeResult: true,
	RolePaymentFees: true,
}

// AllRoles lists every role the books know, by group, in the order shown:
// the ones every chart has (Roles), then the stock and fixed asset roles.
func AllRoles() []RoleInfo {
	var out []RoleInfo
	for _, r := range Roles() {
		out = append(out, RoleInfo{r, GroupCore})
	}
	for _, r := range StockRoles() {
		out = append(out, RoleInfo{r, GroupStock})
	}
	for _, r := range AssetRoles() {
		out = append(out, RoleInfo{r, GroupAssets})
	}
	return out
}

// Known reports whether r is one of AllRoles.
func (r Role) Known() bool {
	for _, x := range AllRoles() {
		if x.Role == r {
			return true
		}
	}
	return false
}

// ProfitAndLoss reports whether r takes a profit and loss account.
func (r Role) ProfitAndLoss() bool { return profitAndLossRoles[r] }

// Holder is the chart's account with role r, or nil.
func Holder(chart []Account, r Role) *Account {
	for _, a := range chart {
		if a.Role == r {
			out := a
			return &out
		}
	}
	return nil
}

// CheckRolePick says whether role r can move to account id. currentInUse
// tells whether the account holding r now has entries that cannot be
// booked again elsewhere (made by hand, opening balances, imports): those
// keep their accounts, so the role stays where it is. Entries posting
// made from documents do not count: they are booked again on the new
// account. A missing role can be given to any free account of the right
// kind.
func CheckRolePick(chart []Account, r Role, id string, currentInUse bool) error {
	if !r.Known() {
		return ErrRoleUnknown
	}
	var picked *Account
	for _, a := range chart {
		if a.ID == id {
			out := a
			picked = &out
		}
	}
	if picked == nil {
		return ErrRoleAccountUnknown
	}
	if picked.Role == r {
		return nil
	}
	if picked.Archived() {
		return ErrRoleAccountArchived
	}
	if picked.Role != "" {
		return ErrRoleAccountTaken
	}
	if picked.Type.ProfitAndLoss() != r.ProfitAndLoss() {
		return ErrRoleAccountType
	}
	if Holder(chart, r) != nil && currentInUse {
		return ErrRoleInUse
	}
	return nil
}
