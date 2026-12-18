//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// backfillWoo answers GetOrder from its orders by id; nothing else is asked.
type backfillWoo struct {
	integrationsDomain.WooClient
	orders  map[string]integrationsDomain.WooOrder
	fetched []string
}

func (w *backfillWoo) GetOrder(_ context.Context, id string) (*integrationsDomain.WooOrder, error) {
	w.fetched = append(w.fetched, id)
	o := w.orders[id]
	return &o, nil
}

func (w *backfillWoo) ClientFor(context.Context, string) (integrationsDomain.WooClient, error) {
	return w, nil
}

// The backfill lines the shipping and fees of orders saved before they
// were lines -- and only those: an order without any, or already lined,
// is not touched, and a second run finds nothing.
func TestBackfillOrderChargeLines_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	connID := seedConnectionOf(t, db, ctx, integrationsDomain.ProviderWooCommerce)
	codeRepo := repositories.NewVATCodeRepo(db)
	codes := []vat.Code{
		{TenantID: tid, Key: "sales_high", Name: "21%", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true},
		{TenantID: tid, Key: "sales_low", Name: "9%", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true, IsDefault: true, Position: 1},
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return codeRepo.CreateAll(ctx, codes) }))
	high, low := codes[0].ID, codes[1].ID
	orders := repositories.NewSalesOrderRepo(db)
	lines := repositories.NewSalesOrderLineItemRepo(db)
	originRepo := repositories.NewSalesOrderOriginRepo(db)

	type seed struct {
		order   omsDomain.SalesOrder
		goods   omsDomain.SalesOrderLineItem
		charges []omsDomain.SalesOrderLineItem
		woo     bool
		wooID   string
	}
	seeds := map[string]*seed{
		// Shipping charged at 0% beside 9% goods.
		"zero": {order: omsDomain.SalesOrder{ShippingTotalMinorUnits: 495, TaxTotalMinorUnits: 90, TotalMinorUnits: 1585},
			goods: omsDomain.SalesOrderLineItem{TotalMinorUnits: 1000, TotalTaxMinorUnits: 90, VATCodeID: &low}},
		// Prices with VAT, shipping at 21%.
		"incl": {order: omsDomain.SalesOrder{ShippingTotalMinorUnits: 605, TaxTotalMinorUnits: 315, TotalMinorUnits: 1815},
			goods: omsDomain.SalesOrderLineItem{TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true, VATCodeID: &high}},
		// A Woo order whose fee was never kept: only its total shows it.
		"woo": {order: omsDomain.SalesOrder{ShippingTotalMinorUnits: 400, TaxTotalMinorUnits: 135, TotalMinorUnits: 1635},
			goods: omsDomain.SalesOrderLineItem{TotalMinorUnits: 1000, TotalTaxMinorUnits: 90, VATCodeID: &low}, woo: true, wooID: "7001"},
		// The same, its shipping charged at 0%.
		"woozero": {order: omsDomain.SalesOrder{ShippingTotalMinorUnits: 545, TaxTotalMinorUnits: 99, TotalMinorUnits: 1744},
			goods: omsDomain.SalesOrderLineItem{TotalMinorUnits: 1000, TotalTaxMinorUnits: 90, VATCodeID: &low}, woo: true, wooID: "7002"},
		"nothing": {order: omsDomain.SalesOrder{TaxTotalMinorUnits: 90, TotalMinorUnits: 1090},
			goods: omsDomain.SalesOrderLineItem{TotalMinorUnits: 1000, TotalTaxMinorUnits: 90}},
		"lined": {order: omsDomain.SalesOrder{ShippingTotalMinorUnits: 500, TaxTotalMinorUnits: 135, TotalMinorUnits: 1635},
			goods:   omsDomain.SalesOrderLineItem{TotalMinorUnits: 1000, TotalTaxMinorUnits: 90},
			charges: []omsDomain.SalesOrderLineItem{{Kind: omsDomain.LineKindShipping, TotalMinorUnits: 500, TotalTaxMinorUnits: 45}}},
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		for name, s := range seeds {
			o := s.order
			o.TenantID, o.Number, o.WarehouseID, o.Status, o.CurrencyCode = tid, name, warehouseID, omsDomain.SalesOrderStatusCompleted, "EUR"
			o.OccurredAt, o.CreatedAt, o.UpdatedAt = now, now, now
			if err := orders.Create(ctx, &o); err != nil {
				return err
			}
			s.order = o
			g := s.goods
			g.TenantID, g.SalesOrderID, g.SKUID, g.Name, g.Quantity, g.CreatedAt = tid, o.ID, &skuID, "Coffee", 1, now
			if err := lines.Create(ctx, &g); err != nil {
				return err
			}
			for _, c := range s.charges {
				c.TenantID, c.SalesOrderID, c.Quantity, c.CreatedAt = tid, o.ID, 1, now
				if err := lines.Create(ctx, &c); err != nil {
					return err
				}
			}
			if s.woo {
				if err := originRepo.Save(ctx, &integrationsDomain.SalesOrderOrigin{TenantID: tid, SalesOrderID: o.ID, Origin: integrationsDomain.OriginWooCommerce,
					ConnectionID: &connID, ExternalOrderID: s.wooID, CreatedAt: now}); err != nil {
					return err
				}
			}
		}
		return nil
	}))

	icePack := []integrationsDomain.WooFeeLine{{Name: "Ice pack", Total: "1.00", TotalTax: "0.09"}}
	woo := &backfillWoo{orders: map[string]integrationsDomain.WooOrder{
		"7001": {ShippingLines: []integrationsDomain.WooShippingLine{{MethodTitle: "PostNL", Total: "4.00", TotalTax: "0.36"}}, FeeLines: icePack},
		"7002": {ShippingLines: []integrationsDomain.WooShippingLine{{MethodTitle: "PostNL", Total: "5.45", TotalTax: "0.00"}}, FeeLines: icePack},
	}}
	outbox := repositories.NewOutboxRepository(db)
	uc := appchannels.NewBackfillOrderChargeLinesUseCase(db, orders, orders, lines, appintegrations.NewSalesOrderOrigins(originRepo), woo,
		apptax.NewSalesLineCodes(codeRepo, repositories.NewExternalTaxClassLinkRepo(db), postingapp.NewOrderProblems(repositories.NewPostingRepo(db), outbox, nil)), outbox)

	result, err := uc.Execute(ctx, appchannels.BackfillOrderChargeLinesInput{})
	require.NoError(t, err)
	assert.Equal(t, 4, result.Processed, "zero, incl, woo and woozero")
	assert.Equal(t, 6, result.LinesCreated)
	assert.Empty(t, result.Errors)
	assert.Empty(t, result.OffTotal)
	assert.Empty(t, result.NextCursor)
	assert.ElementsMatch(t, []string{"7001", "7002"}, woo.fetched)

	chargesOf := func(name string) ([]omsDomain.SalesOrderLineItem, *omsDomain.SalesOrder) {
		var charges []omsDomain.SalesOrderLineItem
		var order *omsDomain.SalesOrder
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			all, err := lines.ListAllBySalesOrder(ctx, seeds[name].order.ID)
			if err != nil {
				return err
			}
			_, charges = omsDomain.SplitLines(all)
			order, err = orders.FindByID(ctx, seeds[name].order.ID)
			return err
		}))
		return charges, order
	}

	zero, zeroOrder := chargesOf("zero")
	require.Len(t, zero, 1)
	assert.Equal(t, int64(495), zero[0].TotalMinorUnits, "the amount paid stays")
	assert.Equal(t, int64(41), zero[0].TotalTaxMinorUnits, "the goods' 9% taken out of it")
	assert.True(t, zero[0].TotalIncludesTax)
	assert.Equal(t, low, *zero[0].VATCodeID)
	assert.Equal(t, int64(1585), zeroOrder.TotalMinorUnits, "the total stays")
	assert.Equal(t, int64(90+41), zeroOrder.TaxTotalMinorUnits)

	incl, inclOrder := chargesOf("incl")
	require.Len(t, incl, 1)
	assert.Equal(t, int64(105), incl[0].TotalTaxMinorUnits)
	assert.True(t, incl[0].TotalIncludesTax)
	assert.Equal(t, high, *incl[0].VATCodeID)
	assert.Equal(t, int64(315), inclOrder.TaxTotalMinorUnits, "unchanged")

	wooLines, wooOrder := chargesOf("woo")
	require.Len(t, wooLines, 2)
	assert.Equal(t, "PostNL", wooLines[0].Name)
	assert.Equal(t, int64(36), wooLines[0].TotalTaxMinorUnits)
	assert.Equal(t, omsDomain.LineKindFee, wooLines[1].Kind)
	assert.Equal(t, int64(100), wooLines[1].TotalMinorUnits)
	assert.Equal(t, low, *wooLines[1].VATCodeID)
	assert.Equal(t, "Ice pack", wooOrder.FeeLabel)
	assert.Equal(t, int64(100), wooOrder.FeeTotalMinorUnits)
	assert.Equal(t, int64(135), wooOrder.TaxTotalMinorUnits)

	wooZero, wooZeroOrder := chargesOf("woozero")
	require.Len(t, wooZero, 2)
	assert.Equal(t, int64(545), wooZero[0].TotalInclTax(), "the amount paid stays")
	assert.Equal(t, int64(45), wooZero[0].TotalTaxMinorUnits, "the goods' 9% taken out of it")
	assert.Equal(t, low, *wooZero[0].VATCodeID)
	assert.Equal(t, int64(1744), wooZeroOrder.TotalMinorUnits)
	assert.Equal(t, int64(99+45), wooZeroOrder.TaxTotalMinorUnits)

	lined, _ := chargesOf("lined")
	assert.Len(t, lined, 1, "an order already lined is left alone")

	again, err := uc.Execute(ctx, appchannels.BackfillOrderChargeLinesInput{})
	require.NoError(t, err)
	assert.Zero(t, again.Processed, "a second run finds nothing")
}
