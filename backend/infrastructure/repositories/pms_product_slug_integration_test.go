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

// Two products of one name made at the same moment both pass the use
// case's slug check; the second insert must still answer "slug taken", not
// an internal error.
func TestProductRepo_Integration_CreateWithATakenSlugIsDuplicateSlug(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewProductRepo(db)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	product := func(ctx context.Context) *pmsDomain.Product {
		return &pmsDomain.Product{TenantID: tenant.IDFromContext(ctx), Name: "Carne seca", Slug: "carne-seca", Status: pmsDomain.ProductStatusActive, CreatedAt: at, UpdatedAt: at}
	}

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, product(ctx)) }))
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, product(ctx)) })

	assert.ErrorIs(t, err, pmsDomain.ErrDuplicateSlug)
}
