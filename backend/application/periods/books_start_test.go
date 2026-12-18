package periods_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestSetBooksStart_laysTheYearsOutFromTheDay(t *testing.T) {
	svc, st, out := setUp(t, "2026-05-10")
	owner := ctxAs(tenant.RoleCustomerOwner)
	_, err := svc.Overview(owner)
	require.NoError(t, err)
	st.state = periods.BooksStartState{Entries: 7, VATElsewhere: 1}

	ov, err := svc.SetBooksStart(owner, dp("2026-01-01"))
	require.NoError(t, err)
	assert.Equal(t, []string{"2026-01-01..2026-12-31"}, spans(ov.Years))
	assert.Equal(t, []string{"2026-01-01..2026-03-31", "2026-04-01..2026-06-30"}, spans(ov.VAT))
	assert.Equal(t, dp("2026-01-01"), ov.BooksFrom)
	assert.Equal(t, dp("2026-01-01"), ov.Lock.FirstOpen())
	assert.Equal(t, 1, st.locked, "posting is held while the start moves")
	require.Len(t, st.removed, 1)
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.books_start.changed", ev.Subject)
	data := ev.Payload["data"].(map[string]any)
	assert.Equal(t, "2026-01-01", data["from"])
	assert.EqualValues(t, 7, data["entries"])
	assert.NotContains(t, data, "previous")

	_, err = svc.SetBooksStart(owner, dp("2026-01-01"))
	require.NoError(t, err)
	assert.Len(t, out.Events, 1, "no change, no event")
	assert.Len(t, st.removed, 1)

	st.state = periods.BooksStartState{}
	_, err = svc.SetBooksStart(owner, dp("2025-06-01"))
	require.NoError(t, err)
	assert.Len(t, st.removed, 1, "moving it back removes nothing")
	require.Len(t, out.Events, 2)
}

func TestSetBooksStart_refused(t *testing.T) {
	svc, st, out := setUp(t, "2026-05-10")
	owner := ctxAs(tenant.RoleCustomerOwner)
	_, err := svc.SetBooksStart(ctxAs(tenant.RoleCustomerAdmin), dp("2026-01-01"))
	assert.ErrorIs(t, err, periodsapp.ErrBooksStartOwnerOnly)
	_, err = svc.SetBooksStart(owner, dp("2026-01-15"))
	assert.ErrorIs(t, err, periods.ErrBooksStartDay)
	_, err = svc.SetBooksStart(owner, dp("2026-06-01"))
	assert.ErrorIs(t, err, periods.ErrBooksStartFuture)
	st.state = periods.BooksStartState{OwnEntries: 1}
	_, err = svc.SetBooksStart(owner, dp("2026-01-01"))
	assert.ErrorIs(t, err, periods.ErrBooksStartBlocked)

	p, err := svc.PreviewBooksStart(ctxAs(tenant.RoleCustomerAdmin), dp("2026-01-01"))
	require.NoError(t, err, "a preview says why instead")
	assert.Equal(t, []periods.BooksStartBlocker{periods.BooksOwnEntries}, p.State.Blockers())
	assert.Nil(t, st.books)
	assert.Empty(t, st.removed)
	assert.Empty(t, out.Events)
}

// A super admin works on the shop of their token like its owner: the
// periods are read and changed for that shop only, never with the row
// security bypassed, so another shop's closed years or filed periods can
// neither block nor be counted (#14, #127).
func TestSetBooksStart_superAdminWorksOnTheirShopOnly(t *testing.T) {
	svc, st, _ := setUp(t, "2026-05-10")
	admin := tenant.WithSuperAdmin(ctxAs(tenant.RoleSuperAdmin))

	_, err := svc.SetBooksStart(admin, dp("2026-01-01"))

	require.NoError(t, err)
	assert.False(t, st.stateAsAdmin, "read as the shop, not with RLS bypassed")
	assert.Equal(t, tenantID, st.stateTenant)

	_, err = svc.SetBooksStart(tenant.WithSuperAdmin(tenant.WithRole(context.Background(), tenant.RoleSuperAdmin)), dp("2026-01-01"))
	assert.ErrorIs(t, err, periodsapp.ErrNoShop, "no shop to work on")
}
