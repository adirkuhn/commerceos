package ledger_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

func TestRoles_lists_every_role_once_in_its_group(t *testing.T) {
	seen := map[ledger.Role]bool{}
	groups := map[ledger.RoleGroup]int{}
	for _, r := range ledger.AllRoles() {
		assert.False(t, seen[r.Role], "role %s twice", r.Role)
		seen[r.Role] = true
		groups[r.Group]++
	}
	assert.Equal(t, 11, groups[ledger.GroupCore])
	assert.Equal(t, len(ledger.StockRoles()), groups[ledger.GroupStock])
	assert.Equal(t, len(ledger.AssetRoles()), groups[ledger.GroupAssets])
	assert.True(t, ledger.RoleDebtors.Known())
	assert.False(t, ledger.Role("nonsense").Known())
}

func TestRole_ProfitAndLoss(t *testing.T) {
	assert.True(t, ledger.RoleSales.ProfitAndLoss())
	assert.True(t, ledger.RoleDepreciation.ProfitAndLoss())
	assert.True(t, ledger.RolePaymentFees.ProfitAndLoss())
	assert.False(t, ledger.RoleDebtors.ProfitAndLoss())
	assert.False(t, ledger.RoleResult.ProfitAndLoss(), "the result account is equity")
}

func chart() []ledger.Account {
	return []ledger.Account{
		{ID: "deb", Code: "1300", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors},
		{ID: "deb2", Code: "1310", Type: ledger.CurrentAssets},
		{ID: "rev", Code: "8000", Type: ledger.Revenue, Role: ledger.RoleSales},
		{ID: "rev2", Code: "8010", Type: ledger.Revenue},
		{ID: "cred", Code: "1600", Type: ledger.CurrentLiabilities, Role: ledger.RoleCreditors},
	}
}

func TestCheckRolePick(t *testing.T) {
	cases := []struct {
		name    string
		role    ledger.Role
		account string
		inUse   bool
		want    error
	}{
		{"another balance sheet account", ledger.RoleDebtors, "deb2", false, nil},
		{"the same account again", ledger.RoleDebtors, "deb", true, nil},
		{"another revenue account for sales", ledger.RoleSales, "rev2", false, nil},
		{"unknown role", ledger.Role("x"), "deb2", false, ledger.ErrRoleUnknown},
		{"account not in the chart", ledger.RoleDebtors, "nope", false, ledger.ErrRoleAccountUnknown},
		{"account with another role", ledger.RoleDebtors, "cred", false, ledger.ErrRoleAccountTaken},
		{"profit and loss account for a balance sheet role", ledger.RoleDebtors, "rev2", false, ledger.ErrRoleAccountType},
		{"balance sheet account for a profit and loss role", ledger.RoleSales, "deb2", false, ledger.ErrRoleAccountType},
		{"current account already has entries", ledger.RoleDebtors, "deb2", true, ledger.ErrRoleInUse},
		{"a missing role can always be given", ledger.RoleSuspense, "deb2", true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.ErrorIs(t, ledger.CheckRolePick(chart(), c.role, c.account, c.inUse), c.want)
			if c.want == nil {
				assert.NoError(t, ledger.CheckRolePick(chart(), c.role, c.account, c.inUse))
			}
		})
	}
}

func TestHolder(t *testing.T) {
	assert.Equal(t, "deb", ledger.Holder(chart(), ledger.RoleDebtors).ID)
	assert.Nil(t, ledger.Holder(chart(), ledger.RoleSuspense))
}
