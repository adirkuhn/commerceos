//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A channel's own reference for the item sold (Bol's offer reference)
// and its id of the line (Woo's order item id) are kept on the line as at
// sale time; a line without them reads back empty.
func TestSalesOrderLineItemRepo_Integration_ChannelReferenceRoundTrips(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	salesOrderRepo := repositories.NewSalesOrderRepo(db)
	lineItemRepo := repositories.NewSalesOrderLineItemRepo(db)

	var withRef, withoutRef string
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		order := omsDomain.SalesOrder{
			TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID,
			Status: omsDomain.SalesOrderStatusProcessing, CurrencyCode: "EUR", TotalMinorUnits: 1000,
			OccurredAt: now, CreatedAt: now, UpdatedAt: now,
		}
		if err := salesOrderRepo.Create(ctx, &order); err != nil {
			return err
		}
		a := omsDomain.SalesOrderLineItem{TenantID: tenant.IDFromContext(ctx), SalesOrderID: order.ID, SKUID: &skuID,
			Name: "Carne Seca", Quantity: 1, PriceMinorUnits: 500, ChannelReference: "SHELF-A3", ChannelLineID: "11", CreatedAt: now}
		if err := lineItemRepo.Create(ctx, &a); err != nil {
			return err
		}
		b := omsDomain.SalesOrderLineItem{TenantID: tenant.IDFromContext(ctx), SalesOrderID: order.ID, SKUID: &skuID,
			Name: "Widget", Quantity: 1, PriceMinorUnits: 500, CreatedAt: now}
		if err := lineItemRepo.Create(ctx, &b); err != nil {
			return err
		}
		withRef, withoutRef = a.ID, b.ID
		return nil
	})
	require.NoError(t, err)

	var a, b *omsDomain.SalesOrderLineItem
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		if a, err = lineItemRepo.FindByID(ctx, withRef); err != nil {
			return err
		}
		b, err = lineItemRepo.FindByID(ctx, withoutRef)
		return err
	})
	require.NoError(t, err)
	assert.Equal(t, "SHELF-A3", a.ChannelReference)
	assert.Equal(t, "11", a.ChannelLineID, "the channel's own id of the line")
	assert.Empty(t, b.ChannelReference)
	assert.Empty(t, b.ChannelLineID)
}
