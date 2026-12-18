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

// TestShipmentRepo_Integration_FindBySalesOrderIDs reads the labels of
// several orders in one go, only the orders asked for.
func TestShipmentRepo_Integration_FindBySalesOrderIDs(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	a := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	b := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	other := seedSalesOrderForPickingDB(t, db, ctx, warehouseID)
	connectionID := seedMyParcelConnection(t, db, ctx)
	repo := repositories.NewShipmentRepo(db)

	var got []shippingDomain.Shipment
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		for i, orderID := range []string{a, b, other} {
			s := shippingDomain.Shipment{
				TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, ConnectionID: connectionID,
				Carrier: shippingDomain.CarrierPostNL, ExternalShipmentID: orderID, Barcode: []string{"A", "B", "X"}[i],
				Status: 1, StatusMain: "registered", LabelFormat: shippingDomain.LabelFormatPDF, PackageType: shippingDomain.PackageTypePackage,
				RecipientPerson: "Jane", RecipientCity: "Amsterdam", RecipientCC: "NL",
			}
			if err := repo.Create(ctx, &s); err != nil {
				return err
			}
		}
		var err error
		got, err = repo.FindBySalesOrderIDs(ctx, []string{a, b})
		return err
	}))

	barcodes := []string{}
	for _, s := range got {
		barcodes = append(barcodes, s.Barcode)
	}
	assert.ElementsMatch(t, []string{"A", "B"}, barcodes)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		none, err := repo.FindBySalesOrderIDs(ctx, nil)
		assert.Empty(t, none)
		return err
	}))
}
