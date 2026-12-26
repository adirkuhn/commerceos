//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The language an order was placed in round-trips; one without is
// unknown, and a language CommerceOS does not speak is refused by the
// table.
func TestSalesOrderRepo_Integration_Language(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewSalesOrderRepo(db)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)

	var dutch, old string
	var stored, oldStored *omsDomain.SalesOrder
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		o := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR",
			Status: omsDomain.SalesOrderStatusProcessing, Language: locale.Dutch, OccurredAt: time.Now(), CreatedAt: time.Now()}
		if err := repo.Create(ctx, &o); err != nil {
			return err
		}
		dutch = o.ID
		unknown := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR",
			Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: time.Now(), CreatedAt: time.Now()}
		if err := repo.Create(ctx, &unknown); err != nil {
			return err
		}
		old = unknown.ID
		var err error
		if stored, err = repo.FindByID(ctx, dutch); err != nil {
			return err
		}
		oldStored, err = repo.FindByID(ctx, old)
		return err
	}))
	assert.Equal(t, locale.Dutch, stored.Language)
	assert.Equal(t, locale.Locale(""), oldStored.Language)

	err := db.Exec(`UPDATE sales_orders SET language = 'de' WHERE id = ?`, dutch).Error
	assert.ErrorContains(t, err, "sales_orders_language_check")
}
