package bookkeeping_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// roleChart keeps accounts in memory, which of them have lines, and
// which have lines other than posted ones (own).
type roleChart struct {
	accounts []ledger.Account
	lines    map[string]bool
	own      map[string]bool
}

func (c *roleChart) AccountsWithOwnLines(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if c.own[id] {
			out[id] = true
		}
	}
	return out, nil
}

// rebooker records the accounts whose posted documents are to be booked
// again.
type rebooker struct{ forgot []string }

func (r *rebooker) ForgetAutoPostedOn(_ context.Context, accountID string) error {
	r.forgot = append(r.forgot, accountID)
	return nil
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
	}, lines: map[string]bool{"rev": true}, own: map[string]bool{"rev": true}}
}

// A use whose account only has posted entries moves, and the documents
// posted on the old account are booked again on the new one.
func TestAssignLedgerRole_moves_a_use_with_only_posted_entries(t *testing.T) {
	chart := newRoleChart()
	chart.own = map[string]bool{}
	chart.accounts = append(chart.accounts, ledger.Account{ID: "rev2", Type: ledger.Revenue})
	out := &eventrecordtest.Outbox{}
	rb := &rebooker{}
	got, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), chart, out).WithRebooker(rb).Assign(shopCtx(), ledger.RoleSales, "rev2")
	require.NoError(t, err)
	assert.Equal(t, "rev2", got.Account.ID)
	assert.Equal(t, []string{"rev"}, rb.forgot)
	assert.Equal(t, []string{events.LedgerRoleAssigned.Subject, events.PostingCatchUpRequested.Subject}, out.Subjects())
	assert.Equal(t, true, out.Events[0].Payload["data"].(map[string]any)["rebooked"])
}

// Without a way to book the documents again the use stays put.
func TestAssignLedgerRole_without_rebooker_keeps_a_booked_use(t *testing.T) {
	chart := newRoleChart()
	chart.own = map[string]bool{}
	chart.accounts = append(chart.accounts, ledger.Account{ID: "rev2", Type: ledger.Revenue})
	_, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), chart, &eventrecordtest.Outbox{}).Assign(shopCtx(), ledger.RoleSales, "rev2")
	assert.ErrorIs(t, err, ledger.ErrRoleInUse)
}

func TestListLedgerRoles_tells_posted_only_from_locked(t *testing.T) {
	chart := newRoleChart()
	chart.own = map[string]bool{}
	got, err := appbookkeeping.NewLedgerRolesUseCase(newMockGormDB(t), chart, &eventrecordtest.Outbox{}).WithRebooker(&rebooker{}).List(shopCtx())
	require.NoError(t, err)
	for _, r := range got {
		if r.Role == ledger.RoleSales {
			assert.False(t, r.InUse, "only posted entries: the use can move")
			assert.True(t, r.Rebooks)
		}
	}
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
