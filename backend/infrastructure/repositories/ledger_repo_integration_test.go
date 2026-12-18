//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestLedgerRepo_SetUpADutchChartThenList(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	accounts := repositories.NewLedgerRepo(db)
	setups := repositories.NewLedgerSetupRepo(db)
	tenantID, ctx := newTestTenant()
	plan, err := ledger.Plan(chartscheme.DutchRGS, ledger.SuggestedSections(chartscheme.DutchRGS), "en")
	require.NoError(t, err)
	for i := range plan {
		plan[i].TenantID = tenantID
	}

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		before, err := setups.Get(ctx)
		require.NoError(t, err)
		assert.Nil(t, before, "not set up yet")

		require.NoError(t, accounts.CreateAll(ctx, plan))
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tenantID, Scheme: chartscheme.DutchRGS, SetUpAt: time.Now().UTC()}))

		got, err := accounts.List(ctx)
		require.NoError(t, err)
		require.Len(t, got, len(plan))
		assert.Equal(t, ledger.RoleBank, got[0].Role)
		assert.NotEmpty(t, got[0].ID)
		setup, err := setups.Get(ctx)
		require.NoError(t, err)
		require.NotNil(t, setup)
		assert.Equal(t, chartscheme.DutchRGS, setup.Scheme)
		return nil
	}))
}

func TestLedgerSetupRepo_OnlyOncePerShop(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	setups := repositories.NewLedgerSetupRepo(db)
	tenantID, ctx := newTestTenant()

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tenantID, SetUpAt: time.Now()}))
		return setups.Save(ctx, ledger.Setup{TenantID: tenantID, SetUpAt: time.Now()})
	})

	assert.Error(t, err)
}

func TestLedgerRepo_TenantsCannotSeeEachOther(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	accounts := repositories.NewLedgerRepo(db)
	setups := repositories.NewLedgerSetupRepo(db)
	tenantA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		plan, _ := ledger.Plan("", nil, "en")
		for i := range plan {
			plan[i].TenantID = tenantA
		}
		require.NoError(t, accounts.CreateAll(ctx, plan))
		return setups.Save(ctx, ledger.Setup{TenantID: tenantA, SetUpAt: time.Now()})
	}))
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		got, err := accounts.List(ctx)
		require.NoError(t, err)
		assert.Empty(t, got)
		setup, err := setups.Get(ctx)
		require.NoError(t, err)
		assert.Nil(t, setup)
		return nil
	}))
}
