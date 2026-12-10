//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An order line that got no VAT code is a posting problem named after the
// order, and trying it again once the shop has the code codes the line.
func TestPostingRepo_Integration_salesOrderProblem(t *testing.T) {
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	index := repositories.NewPostingRepo(db)
	lines := repositories.NewSalesOrderLineItemRepo(db)
	codes := repositories.NewVATCodeRepo(db)
	outbox := &eventrecordtest.Outbox{}
	svc := postingapp.NewService(postingapp.Deps{DB: db, Index: index, Outbox: outbox}).
		WithOrderVATCodes(apptax.NewFillOrderVATCodes(codes, lines, repositories.NewSalesOrderOriginRepo(db)))

	var orderID, lineID string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		order := omsDomain.SalesOrder{TenantID: tid, Number: "1042", WarehouseID: warehouseID,
			Status: omsDomain.SalesOrderStatusCompleted, CurrencyCode: "EUR", TotalMinorUnits: 11900,
			OccurredAt: now, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repositories.NewSalesOrderRepo(db).Create(ctx, &order))
		li := omsDomain.SalesOrderLineItem{TenantID: tid, SalesOrderID: order.ID, Name: "Wine", Quantity: 1,
			PriceMinorUnits: 10000, TotalMinorUnits: 10000, TotalTaxMinorUnits: 1900, CreatedAt: now}
		require.NoError(t, lines.Create(ctx, &li))
		orderID, lineID = order.ID, li.ID
		return postingapp.NewOrderProblems(index, outbox, nil).Record(ctx, orderID, "VAT_CODE_NONE_FOR_SALES_LINE")
	}))

	list, err := svc.Problems(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, posting.SalesOrder, list[0].SourceType)
	assert.Equal(t, "1042", list[0].Label)

	after, err := svc.Retry(ctx, list[0].ID)
	require.NoError(t, err)
	require.NotNil(t, after, "the shop has no 19% code yet")

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points, boxes, active) VALUES (?, '19%', 'sales', 1900, '[]', true)`, tid).Error
	}))
	after, err = svc.Retry(ctx, list[0].ID)
	require.NoError(t, err)
	assert.Nil(t, after, "coded: the problem is gone")
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		li, err := lines.FindByID(ctx, lineID)
		require.NoError(t, err)
		assert.NotNil(t, li.VATCodeID)
		return nil
	}))
}

// SetDefault moves the one default a shop has (a unique index).
func TestVATCodeRepo_Integration_setDefault(t *testing.T) {
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	codes := repositories.NewVATCodeRepo(db)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		list := []vat.Code{
			{TenantID: tid, Name: "Standard", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{}, Active: true, IsDefault: true},
			{TenantID: tid, Key: "sales_low", Name: "9%", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true, Position: 1},
		}
		require.NoError(t, codes.CreateAll(ctx, list))
		require.NoError(t, codes.SetDefault(ctx, list[1].ID))
		got, err := codes.List(ctx)
		require.NoError(t, err)
		for _, c := range got {
			assert.Equal(t, c.ID == list[1].ID, c.IsDefault, c.Name)
		}
		require.NoError(t, codes.SetDefault(ctx, ""))
		got, err = codes.List(ctx)
		require.NoError(t, err)
		for _, c := range got {
			assert.False(t, c.IsDefault)
		}
		return nil
	}))
}

// An imported order reads the shop's VAT codes and class links once: two
// small reads by tenant, fast however many other shops fill the tables.
// Run as the app role, so RLS scopes the reads as in production.
func TestSalesLineCodes_Integration_fastAtVolume(t *testing.T) {
	super, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	tid, ctx := newTestTenant()
	require.NoError(t, super.Exec(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
		SELECT t, 'k' || g, 'Code ' || g, 'sales', (g % 3) * 900, '["1a"]', true, g
		FROM (SELECT gen_random_uuid() t FROM generate_series(1, 2000)) shops CROSS JOIN generate_series(1, 60) g`).Error)
	require.NoError(t, super.Exec(`INSERT INTO external_tax_class_links (tenant_id, provider, external_slug, vat_code_id)
		SELECT tenant_id, 'woocommerce', key, id FROM vat_codes WHERE position <= 4`).Error)
	require.NoError(t, super.Exec(`ANALYZE vat_codes; ANALYZE external_tax_class_links`).Error)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return codesForShop(ctx, tid)
	}))
	lineCodes := apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db), nil)

	start := time.Now()
	for range 500 {
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			o, err := lineCodes.ForOrder(ctx, "woocommerce")
			if err != nil {
				return err
			}
			require.NotNil(t, o.Class("standard"), "the shop's own link, and only its")
			return nil
		}))
	}
	// Under RLS alone each read scanned every shop's codes: about 28s here.
	took := time.Since(start)
	t.Logf("500 orders' code reads: %s", took)
	assert.Less(t, took, 5*time.Second, "500 orders' code reads among 120k codes of 2000 shops")
}

func codesForShop(ctx context.Context, tid string) error {
	var id string
	if err := tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, is_default)
		VALUES (?, 'sales_low', '9%', 'sales', 900, '["1b"]', true, true) RETURNING id`, tid).Scan(&id).Error; err != nil {
		return err
	}
	return tx(ctx).Exec(`INSERT INTO external_tax_class_links (tenant_id, provider, external_slug, vat_code_id) VALUES (?, 'woocommerce', 'standard', ?)`, tid, id).Error
}
