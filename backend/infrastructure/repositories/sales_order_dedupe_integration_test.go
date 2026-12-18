//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A sales order is one per (origin, connection, external order id): the
// same shop order from the same connection twice is refused as imported
// already (any import, any source), while the same number from another
// connection, or from another system without one, is another order.
func TestSalesOrderDedupe_Integration_onePerOriginConnectionAndExternalID(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	shopA := seedWooConnection(t, db, ctx, "https://a.example")
	shopB := seedWooConnection(t, db, ctx, "https://b.example")
	n := 0
	save := func(origin integrationsDomain.Origin, conn *string, external string) error {
		n++
		order := insertLegacyOrder(t, db, ctx, warehouseID, "manual", "seed-"+string(rune('a'+n)), nil, "")
		o, err := integrationsDomain.NewSalesOrderOrigin(integrationsDomain.SalesOrderOriginInput{
			TenantID: tenantID, SalesOrderID: order, Origin: origin, ConnectionID: conn, ExternalOrderID: external,
		})
		require.NoError(t, err)
		return tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			return repositories.NewSalesOrderOriginRepo(db).Save(ctx, &o)
		})
	}

	require.NoError(t, save(integrationsDomain.OriginWooCommerce, &shopA, "1001"))
	assert.ErrorIs(t, save(integrationsDomain.OriginWooCommerce, &shopA, "1001"), integrationsDomain.ErrExternalOrderAlreadyImported)
	assert.NoError(t, save(integrationsDomain.OriginWooCommerce, &shopB, "1001"), "another shop's order #1001")
	require.NoError(t, save(integrationsDomain.OriginPOS, nil, "1001"))
	assert.ErrorIs(t, save(integrationsDomain.OriginPOS, nil, "1001"), integrationsDomain.ErrExternalOrderAlreadyImported)
}
