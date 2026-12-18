//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	appoms "github.com/adirkuhn/commerceos/application/oms"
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
	t.Parallel()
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

// A manual order codes its lines like a channel's: the user's code, else
// the rate charged; a line no code fits is a posting problem on the order.
func TestCreateSalesOrder_Integration_codesManualLines(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	codes := repositories.NewVATCodeRepo(db)
	index := repositories.NewPostingRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	list := []vat.Code{
		{TenantID: tid, Key: "sales_high", Name: "21%", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true},
		{TenantID: tid, Key: "sales_low", Name: "9%", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true, IsDefault: true, Position: 1},
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return codes.CreateAll(ctx, list) }))
	lines := repositories.NewSalesOrderLineItemRepo(db)
	uc := appoms.NewCreateSalesOrderUseCase(db, repositories.NewSalesOrderRepo(db), appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)),
		lines, repositories.NewSalesOrderLineItemStockMovementRepo(db), repositories.NewSKURepo(db),
		appinventory.NewAllocateSaleStockUseCase(db, repositories.NewStockMovementRepo(db), repositories.NewBatchRepo(db), outbox), outbox,
		apptax.NewSalesLineCodes(codes, repositories.NewExternalTaxClassLinkRepo(db), postingapp.NewOrderProblems(index, outbox, nil)))

	created, err := uc.Execute(ctx, appoms.CreateSalesOrderInput{WarehouseID: warehouseID, CurrencyCode: "EUR", OccurredAt: time.Now(), Number: "M-1",
		LineItems: []appoms.CreateSalesOrderLineItemInput{
			{SKUID: skuID, Name: "Wine", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true},
			{FreeLine: true, Name: "Chosen", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true, VATCodeID: &list[1].ID},
			{FreeLine: true, Name: "Odd", Quantity: 1, PriceMinorUnits: 150, TotalMinorUnits: 150, TotalTaxMinorUnits: 50, TotalIncludesTax: true},
		}})
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		got, err := lines.ListBySalesOrder(ctx, created.SalesOrder.ID)
		require.NoError(t, err)
		byName := map[string]*string{}
		for _, l := range got {
			byName[l.Name] = l.VATCodeID
		}
		require.NotNil(t, byName["Wine"])
		assert.Equal(t, list[0].ID, *byName["Wine"], "the rate charged")
		require.NotNil(t, byName["Chosen"])
		assert.Equal(t, list[1].ID, *byName["Chosen"], "the user's code")
		assert.Nil(t, byName["Odd"])
		return nil
	}))
	problems, err := postingapp.NewService(postingapp.Deps{DB: db, Index: index, Outbox: outbox}).Problems(ctx)
	require.NoError(t, err)
	require.Len(t, problems, 1)
	assert.Equal(t, posting.SalesOrder, problems[0].SourceType)
	assert.Equal(t, "M-1", problems[0].Label)
}

// SetDefault moves the one default a shop has (a unique index).
func TestVATCodeRepo_Integration_setDefault(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	super, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	tid, ctx := newTestTenant()
	shops, reads := volume(2000, 10), volume(500, 5)
	require.NoError(t, super.Exec(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
		SELECT t, 'k' || g, 'Code ' || g, 'sales', (g % 3) * 900, '["1a"]', true, g
		FROM (SELECT gen_random_uuid() t FROM generate_series(1, ?)) shops CROSS JOIN generate_series(1, 60) g`, shops).Error)
	require.NoError(t, super.Exec(`INSERT INTO external_tax_class_links (tenant_id, provider, external_slug, vat_code_id)
		SELECT tenant_id, 'woocommerce', key, id FROM vat_codes WHERE position <= 4`).Error)
	require.NoError(t, super.Exec(`ANALYZE vat_codes; ANALYZE external_tax_class_links`).Error)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return codesForShop(ctx, tid)
	}))
	lineCodes := apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db), nil)

	// Each read takes the shop's own codes through an index, never every
	// shop's codes under RLS alone.
	plans := queryPlans(t, ctx, db, func(ctx context.Context) error {
		_, err := lineCodes.ForOrder(ctx, "woocommerce")
		return err
	})
	assertNoSeqScan(t, plans, "vat_codes", "external_tax_class_links")

	start := time.Now()
	for range reads {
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
	t.Logf("%d orders' code reads: %s", reads, took)
	assertNotSlow(t, took, 5*time.Second, "%d orders' code reads among %d codes of %d shops", reads, 60*shops, shops)
}

func codesForShop(ctx context.Context, tid string) error {
	var id string
	if err := tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, is_default)
		VALUES (?, 'sales_low', '9%', 'sales', 900, '["1b"]', true, true) RETURNING id`, tid).Scan(&id).Error; err != nil {
		return err
	}
	return tx(ctx).Exec(`INSERT INTO external_tax_class_links (tenant_id, provider, external_slug, vat_code_id) VALUES (?, 'woocommerce', 'standard', ?)`, tid, id).Error
}
