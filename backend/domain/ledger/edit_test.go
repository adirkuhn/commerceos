package ledger_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

func ptr[T any](v T) *T { return &v }

func TestNewAccount_trims_and_checks_its_fields(t *testing.T) {
	a, err := ledger.NewAccount("t1", ledger.Draft{Code: " 4500 ", Name: " Office ", Type: ledger.Expenses}, 7)
	require.NoError(t, err)
	assert.Equal(t, ledger.Account{TenantID: "t1", Code: "4500", Name: "Office", Type: ledger.Expenses, Position: 7}, a)

	_, err = ledger.NewAccount("t1", ledger.Draft{Code: " ", Name: "x", Type: ledger.Expenses}, 0)
	assert.ErrorIs(t, err, ledger.ErrAccountCodeRequired)
	_, err = ledger.NewAccount("t1", ledger.Draft{Code: "1", Name: "", Type: ledger.Expenses}, 0)
	assert.ErrorIs(t, err, ledger.ErrAccountNameRequired)
	_, err = ledger.NewAccount("t1", ledger.Draft{Code: "1", Name: "x", Type: "nonsense"}, 0)
	assert.ErrorIs(t, err, ledger.ErrAccountTypeInvalid)
	_, err = ledger.NewAccount("t1", ledger.Draft{Code: "1", Name: "x"}, 0)
	assert.ErrorIs(t, err, ledger.ErrAccountTypeInvalid, "a new account needs a type")
}

func TestApply_number_and_name_change_even_when_booked(t *testing.T) {
	a := ledger.Account{ID: "a", Code: "4500", Name: "Office", Type: ledger.Expenses, Role: ledger.RolePaymentFees}
	got, err := a.Apply(ledger.Change{Code: ptr("4510"), Name: ptr("Fees")}, true)
	require.NoError(t, err)
	assert.Equal(t, "4510", got.Code)
	assert.Equal(t, "Fees", got.Name)
	assert.Equal(t, ledger.RolePaymentFees, got.Role, "a role account can be renamed")
	assert.Equal(t, "4500", a.Code, "the original stays as it was")
}

func TestApply_type_changes_only_while_unbooked(t *testing.T) {
	a := ledger.Account{ID: "a", Code: "4500", Name: "Office", Type: ledger.Expenses}
	got, err := a.Apply(ledger.Change{Type: ptr(ledger.CostOfSales)}, false)
	require.NoError(t, err)
	assert.Equal(t, ledger.CostOfSales, got.Type)

	_, err = a.Apply(ledger.Change{Type: ptr(ledger.CostOfSales)}, true)
	assert.ErrorIs(t, err, ledger.ErrAccountTypeBooked)

	same, err := a.Apply(ledger.Change{Type: ptr(ledger.Expenses)}, true)
	require.NoError(t, err, "sending the same type is no change")
	assert.Equal(t, ledger.Expenses, same.Type)
}

func TestApply_a_role_account_keeps_its_side_of_the_books(t *testing.T) {
	a := ledger.Account{ID: "a", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors}
	_, err := a.Apply(ledger.Change{Type: ptr(ledger.Expenses)}, false)
	assert.ErrorIs(t, err, ledger.ErrRoleAccountType)
	got, err := a.Apply(ledger.Change{Type: ptr(ledger.LiquidAssets)}, false)
	require.NoError(t, err)
	assert.Equal(t, ledger.LiquidAssets, got.Type)
}

func TestApply_rejects_blank_number_or_name(t *testing.T) {
	a := ledger.Account{Code: "1", Name: "x", Type: ledger.Expenses}
	_, err := a.Apply(ledger.Change{Code: ptr("")}, false)
	assert.ErrorIs(t, err, ledger.ErrAccountCodeRequired)
	_, err = a.Apply(ledger.Change{Name: ptr("  ")}, false)
	assert.ErrorIs(t, err, ledger.ErrAccountNameRequired)
}

func TestCheckArchive_and_CheckDelete(t *testing.T) {
	plain := ledger.Account{ID: "a", Type: ledger.Expenses}
	role := ledger.Account{ID: "b", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors}

	assert.NoError(t, plain.CheckArchive())
	assert.ErrorIs(t, role.CheckArchive(), ledger.ErrAccountHasRole)

	assert.NoError(t, plain.CheckDelete(ledger.Usage{}))
	assert.ErrorIs(t, plain.CheckDelete(ledger.Usage{Used: true}), ledger.ErrAccountInUse)
	assert.ErrorIs(t, plain.CheckDelete(ledger.Usage{Booked: true}), ledger.ErrAccountInUse)
	assert.ErrorIs(t, role.CheckDelete(ledger.Usage{}), ledger.ErrAccountHasRole)
}

func TestNextPosition(t *testing.T) {
	assert.Equal(t, 0, ledger.NextPosition(nil))
	assert.Equal(t, 6, ledger.NextPosition([]ledger.Account{{Position: 2}, {Position: 5}, {Position: 0}}))
}

func TestCheckRolePick_refuses_an_archived_account(t *testing.T) {
	now := time.Now()
	c := []ledger.Account{
		{ID: "deb", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors},
		{ID: "old", Type: ledger.CurrentAssets, ArchivedAt: &now},
	}
	assert.ErrorIs(t, ledger.CheckRolePick(c, ledger.RoleDebtors, "old", false), ledger.ErrRoleAccountArchived)
	assert.True(t, c[1].Archived())
	assert.False(t, c[0].Archived())
}
