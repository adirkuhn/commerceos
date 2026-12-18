//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestProductRepo_Integration_CategoryIDs(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	_, ctx := newTestTenant()
	products := repositories.NewProductRepo(db)
	categories := repositories.NewCategoryRepo(db)

	var withCat, withoutCat, catID string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		cat := &pmsDomain.Category{TenantID: tenant.IDFromContext(ctx), Name: "Frozen", Slug: "frozen"}
		if err := categories.Create(ctx, cat); err != nil {
			return err
		}
		catID = cat.ID
		a := &pmsDomain.Product{TenantID: tenant.IDFromContext(ctx), Name: "A", Slug: "a", CategoryID: &cat.ID, Status: pmsDomain.ProductStatusActive, CreatedAt: now, UpdatedAt: now}
		b := &pmsDomain.Product{TenantID: tenant.IDFromContext(ctx), Name: "B", Slug: "b", Status: pmsDomain.ProductStatusActive, CreatedAt: now, UpdatedAt: now}
		if err := products.Create(ctx, a); err != nil {
			return err
		}
		if err := products.Create(ctx, b); err != nil {
			return err
		}
		withCat, withoutCat = a.ID, b.ID
		return nil
	}))

	var got map[string]string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		got, err = products.CategoryIDs(ctx, []string{withCat, withoutCat})
		return err
	}))

	assert.Equal(t, map[string]string{withCat: catID}, got)
}
