//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #343: a stage is told once per shipment; the second add says so.
func TestShipmentMessageStageRepo_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orderID := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	connectionID := seedMyParcelConnection(t, db, ctx)
	stages := repositories.NewShipmentMessageStageRepo()

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		sh := shippingDomain.Shipment{
			TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, ConnectionID: connectionID,
			Carrier: shippingDomain.CarrierPostNL, ExternalShipmentID: "stage-1", Status: 3, StatusMain: "handed_to_carrier",
			LabelFormat: shippingDomain.LabelFormatPDF, PackageType: shippingDomain.PackageTypePackage,
			RecipientPerson: "Jane Doe", RecipientStreet: "Damrak", RecipientNumber: "1", RecipientPostalCode: "1012AB", RecipientCity: "Amsterdam", RecipientCC: "NL",
		}
		require.NoError(t, repositories.NewShipmentRepo(db).Create(ctx, &sh))

		told, err := stages.Told(ctx, sh.ID)
		require.NoError(t, err)
		assert.Empty(t, told)
		added, err := stages.Add(ctx, sh.ID, shippingDomain.StageWithCarrier)
		require.NoError(t, err)
		assert.True(t, added)
		added, err = stages.Add(ctx, sh.ID, shippingDomain.StageWithCarrier)
		require.NoError(t, err)
		assert.False(t, added, "told already")
		_, err = stages.Add(ctx, sh.ID, shippingDomain.StageDelivered)
		require.NoError(t, err)
		told, err = stages.Told(ctx, sh.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, []shippingDomain.MessageStage{shippingDomain.StageWithCarrier, shippingDomain.StageDelivered}, told)
		return nil
	}))
}
