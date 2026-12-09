package bookkeeping_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// roleChart keeps accounts in memory and which of them have lines.
type roleChart struct {
	accounts []ledger.Account
	lines    map[string]bool
}

func (c *roleChart) List(context.Context) ([]ledger.Account, error) { return c.accounts, nil }
func (c *roleChart) AssignRole(_ context.Context, r ledger.Role, id string) error {
	for i := range c.accounts {
		if c.accounts[i].Role == r {
			c.accounts[i].Role = ""
		}
	}
	for i := range c.accounts {
		if c.accounts[i].ID == id {
			c.accounts[i].Role = r
		}
	}
	return nil
}
func (c *roleChart) AccountsWithLines(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if c.lines[id] {
			out[id] = true
		}
	}
	return out, nil
}

func newRoleChart() *roleChart {
	return &roleChart{accounts: []ledger.Account{
		{ID: "deb", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors},
		{ID: "deb2", Code: "1310", Name: "Debtors 2", Type: ledger.CurrentAssets},
		{ID: "rev", Code: "8000", Name: "Sales", Type: ledger.Revenue, Role: ledger.RoleSales},
	}, lines: map[string]bool{"rev": true}}
}

func TestListLedgerRoles(t *testing.T) {
	chart := newRoleChart()
	got, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), chart, &eventrecordtest.Outbox{}).List(shopCtx())
	require.NoError(t, err)
	require.Len(t, got, len(ledger.AllRoles()))
	byRole := map[ledger.Role]appbookkeeping.RoleStatus{}
	for _, r := range got {
		byRole[r.Role] = r
	}
	assert.Equal(t, "deb", byRole[ledger.RoleDebtors].Account.ID)
	assert.False(t, byRole[ledger.RoleDebtors].InUse)
	assert.True(t, byRole[ledger.RoleSales].InUse)
	assert.Nil(t, byRole[ledger.RoleSuspense].Account, "missing")
	assert.Equal(t, ledger.GroupStock, byRole[ledger.RoleStock].Group)
}

func TestListLedgerRoles_emptyWithoutChart(t *testing.T) {
	got, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), &roleChart{}, &eventrecordtest.Outbox{}).List(shopCtx())
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestAssignLedgerRole_movesAFreeRoleAndRecordsIt(t *testing.T) {
	chart := newRoleChart()
	out := &eventrecordtest.Outbox{}
	got, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), chart, out).Assign(shopCtx(), ledger.RoleDebtors, "deb2")
	require.NoError(t, err)
	assert.Equal(t, "deb2", got.Account.ID)
	assert.Equal(t, ledger.Role(""), chart.accounts[0].Role)
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.ledger_role.assigned", ev.Subject)
	data := ev.Payload["data"].(map[string]any)
	assert.Equal(t, "debtors", data["role"])
	assert.Equal(t, "deb", data["previous_account_id"])
}

func TestAssignLedgerRole_refusals(t *testing.T) {
	cases := []struct {
		role ledger.Role
		id   string
		want error
	}{
		{ledger.RoleSales, "deb2", ledger.ErrRoleAccountType},
		{ledger.Role("nope"), "deb2", ledger.ErrRoleUnknown},
		{ledger.RoleDebtors, "rev", ledger.ErrRoleAccountTaken},
	}
	for _, c := range cases {
		_, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), newRoleChart(), &eventrecordtest.Outbox{}).Assign(shopCtx(), c.role, c.id)
		assert.ErrorIs(t, err, c.want, string(c.role))
	}
	chart := newRoleChart()
	chart.accounts = append(chart.accounts, ledger.Account{ID: "rev2", Type: ledger.Revenue})
	_, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), chart, &eventrecordtest.Outbox{}).Assign(shopCtx(), ledger.RoleSales, "rev2")
	assert.ErrorIs(t, err, ledger.ErrRoleInUse, "sales already has entries on its account")
}

func TestAssignLedgerRole_sameAccountChangesNothing(t *testing.T) {
	out := &eventrecordtest.Outbox{}
	_, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), newRoleChart(), out).Assign(shopCtx(), ledger.RoleDebtors, "deb")
	require.NoError(t, err)
	assert.Empty(t, out.Events)
}

func TestAssignLedgerRole_needsAChart(t *testing.T) {
	_, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), &roleChart{}, &eventrecordtest.Outbox{}).Assign(shopCtx(), ledger.RoleDebtors, "x")
	assert.ErrorIs(t, err, ledger.ErrNotSetUp)
}
