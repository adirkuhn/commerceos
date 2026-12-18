//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The role guard's checker: a user holds a rule through a group of their
// own shop, and only there.
func TestGroupPermissions_HasPermission(t *testing.T) {
	t.Parallel()
	// As the app role, so row-level security applies as in production.
	_, dsn := newIntegrationDBAndDSN(t)
	gdb := newAppRoleDB(t, dsn)
	tid, ctx := newTestTenant()
	userID := idgen.NewV4()
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		g := &iamDomain.Group{ID: idgen.NewV4(), TenantID: tid, Name: "Bookkeeping", CreatedAt: time.Now(), UpdatedAt: time.Now()}
		require.NoError(t, repositories.NewGroupRepo(gdb).Create(ctx, g))
		require.NoError(t, repositories.NewUserGroupRepo(gdb).AddMember(ctx, g.ID, userID))
		return repositories.NewGroupPermissionRepo(gdb).Assign(ctx, g.ID, "oms.invoices.create")
	}))

	perms := middleware.NewGroupPermissions(gdb)
	ok, err := perms.HasPermission(ctx, userID, "oms.invoices.create")
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = perms.HasPermission(ctx, userID, "oms.invoices.delete")
	require.NoError(t, err)
	assert.False(t, ok, "only the rule granted")

	_, otherShop := newTestTenant()
	ok, err = perms.HasPermission(otherShop, userID, "oms.invoices.create")
	require.NoError(t, err)
	assert.False(t, ok, "another shop's token sees no groups of this shop")
}
