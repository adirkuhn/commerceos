//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestVATCodeRepo_CreateAllThenListInOrder(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewVATCodeRepo(db)
	tenantID, ctx := newTestTenant()
	codes := vat.SeedFor("NL", "en")
	for i := range codes {
		codes[i].TenantID = tenantID
	}

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.CreateAll(ctx, codes))
		got, err := repo.List(ctx)
		require.NoError(t, err)
		require.Len(t, got, len(codes))
		assert.NotEmpty(t, got[0].ID)
		assert.Equal(t, "sales_high", got[0].Key)
		assert.Equal(t, []string{"1a"}, got[0].Boxes)
		for _, c := range got {
			if c.Key == "sales_exempt" {
				assert.Empty(t, c.Boxes)
			}
		}
		return nil
	}))
}

func TestVATCodeRepo_ASeededKeyExistsOnce(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewVATCodeRepo(db)
	tenantID, ctx := newTestTenant()
	code := vat.Code{TenantID: tenantID, Key: "sales_high", Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100, Active: true}

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.CreateAll(ctx, []vat.Code{code}))
		return repo.CreateAll(ctx, []vat.Code{code})
	})

	assert.Error(t, err)
}

func TestVATCodeRepo_TenantsCannotSeeEachOther(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewVATCodeRepo(db)
	tenantA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return repo.CreateAll(ctx, []vat.Code{{TenantID: tenantA, Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100, Active: true}})
	}))
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		got, err := repo.List(ctx)
		require.NoError(t, err)
		assert.Empty(t, got, "RLS hides another tenant's codes")
		return nil
	}))
}
