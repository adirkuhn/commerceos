//go:build integration

package repositories_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// offTotalSeed is one order to seed: its origin, total, VAT total,
// discount and lines.
type offTotalSeed struct {
	origin   integrationsDomain.Origin
	total    int64
	tax      int64
	discount int64
	at       time.Time
	lines    []omsDomain.SalesOrderLineItem
	id       string
}

type offTotalShop struct {
	db     *gorm.DB
	tid    string
	ctx    context.Context
	low    string
	connID string
	orders *repositories.SalesOrderRepo
	lines  *repositories.SalesOrderLineItemRepo
	n      int
}

func newOffTotalShop(t *testing.T) *offTotalShop {
	t.Helper()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	codes := []vat.Code{{TenantID: tid, Key: "sales_low", Name: "9%", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true, IsDefault: true}}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repositories.NewVATCodeRepo(db).CreateAll(ctx, codes) }))
	return &offTotalShop{db: db, tid: tid, ctx: ctx, low: codes[0].ID, connID: seedConnectionOf(t, db, ctx, integrationsDomain.ProviderWooCommerce),
		orders: repositories.NewSalesOrderRepo(db), lines: repositories.NewSalesOrderLineItemRepo(db)}
}

// tillLines are two 9% lines, €10.90 and €21.80, VAT included.
func (s *offTotalShop) tillLines() []omsDomain.SalesOrderLineItem {
	return []omsDomain.SalesOrderLineItem{
		{Name: "Cheese", Quantity: 1, SubtotalMinorUnits: 1090, TotalMinorUnits: 1090, TotalTaxMinorUnits: 90, TotalIncludesTax: true, VATCodeID: &s.low},
		{Name: "Bread", Quantity: 1, SubtotalMinorUnits: 2180, TotalMinorUnits: 2180, TotalTaxMinorUnits: 180, TotalIncludesTax: true, VATCodeID: &s.low},
	}
}

func (s *offTotalShop) seed(t *testing.T, seeds map[string]*offTotalSeed) {
	t.Helper()
	_, warehouseID := seedProductSKUWarehouse(t, s.db, s.ctx)
	origins := repositories.NewSalesOrderOriginRepo(s.db)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		now := time.Now()
		for name, sd := range seeds {
			at := sd.at
			if at.IsZero() {
				at = now
			}
			o := omsDomain.SalesOrder{TenantID: s.tid, Number: name, WarehouseID: warehouseID, Status: omsDomain.SalesOrderStatusCompleted, CurrencyCode: "EUR",
				TotalMinorUnits: sd.total, TaxTotalMinorUnits: sd.tax, DiscountTotalMinorUnits: sd.discount, OccurredAt: at, CreatedAt: now, UpdatedAt: now}
			if err := s.orders.Create(ctx, &o); err != nil {
				return err
			}
			sd.id = o.ID
			for i, l := range sd.lines {
				l.TenantID, l.SalesOrderID, l.CreatedAt = s.tid, o.ID, now.Add(time.Duration(i)*time.Millisecond)
				if err := s.lines.Create(ctx, &l); err != nil {
					return err
				}
			}
			s.n++
			origin := integrationsDomain.SalesOrderOrigin{TenantID: s.tid, SalesOrderID: o.ID, Origin: sd.origin, ExternalOrderID: name, CreatedAt: now}
			if sd.origin == integrationsDomain.OriginWooCommerce {
				origin.ConnectionID = &s.connID
			}
			if err := origins.Save(ctx, &origin); err != nil {
				return err
			}
		}
		return nil
	}))
}

// invoice makes an invoice from the order; posted puts it in the books.
func (s *offTotalShop) invoice(t *testing.T, orderID, number string, posted bool) {
	t.Helper()
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var id string
		if err := tx(ctx).Raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date, sales_order_id)
			VALUES (?, 'issued', ?, 'EUR', 'en', 'Example Buyer', '2026-10-02', '2026-10-16', ?) RETURNING id`, s.tid, number, orderID).Scan(&id).Error; err != nil {
			return err
		}
		if !posted {
			return nil
		}
		var debtors, sales, entry string
		if err := tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, ?, 'Debtors', 'current_assets') RETURNING id`,
			s.tid, "13"+number[len(number)-2:]).Scan(&debtors).Error; err != nil {
			return err
		}
		if err := tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, ?, 'Sales', 'revenue') RETURNING id`,
			s.tid, "80"+number[len(number)-2:]).Scan(&sales).Error; err != nil {
			return err
		}
		if err := tx(ctx).Raw(`INSERT INTO journal_entries (tenant_id, kind, entry_date, source_type, source_id, source_version)
			VALUES (?, 'auto', '2026-10-02', 'sales_invoice', ?, 1) RETURNING id`, s.tid, id).Scan(&entry).Error; err != nil {
			return err
		}
		return tx(ctx).Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor)
			VALUES (?, ?, 0, ?, 2943), (?, ?, 1, ?, -2943)`, s.tid, entry, debtors, s.tid, entry, sales).Error
	}))
}

func (s *offTotalShop) linesOf(t *testing.T, orderID string) []omsDomain.SalesOrderLineItem {
	t.Helper()
	var out []omsDomain.SalesOrderLineItem
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.lines.ListAllBySalesOrder(ctx, orderID)
		return err
	}))
	return out
}

func (s *offTotalShop) count(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, s.db.Raw(q, args...).Scan(&n).Error)
	return n
}

// The till-discount repair lists what it would do without writing, then
// spreads each discount once -- even when two runs overlap -- leaving
// invoiced, booked and unexplained orders alone, and finds nothing more
// to do after.
func TestSpreadPOSDiscounts_Integration(t *testing.T) {
	t.Parallel()
	s := newOffTotalShop(t)
	spread := s.tillLines()
	spread[0].TotalMinorUnits, spread[0].TotalTaxMinorUnits = 981, 81
	spread[1].TotalMinorUnits, spread[1].TotalTaxMinorUnits = 1962, 162
	// €32.70 of goods, €3.27 off at the till, €29.43 paid.
	seeds := map[string]*offTotalSeed{
		"a":        {origin: integrationsDomain.OriginPOS, total: 2943, tax: 243, discount: 327, lines: s.tillLines()},
		"b":        {origin: integrationsDomain.OriginPOS, total: 2943, tax: 243, discount: 327, lines: s.tillLines()},
		"invoiced": {origin: integrationsDomain.OriginPOS, total: 2943, tax: 243, discount: 327, lines: s.tillLines()},
		"posted":   {origin: integrationsDomain.OriginPOS, total: 2943, tax: 243, discount: 327, lines: s.tillLines()},
		// An item is missing too: the spread would not make it add up.
		"unclear": {origin: integrationsDomain.OriginPOS, total: 2000, tax: 165, discount: 100, lines: s.tillLines()},
		// Already spread, as a new sale is.
		"new": {origin: integrationsDomain.OriginPOS, total: 2943, tax: 243, discount: 327, lines: spread},
		// Lines short of the total: not a discount left on the order.
		"short": {origin: integrationsDomain.OriginPOS, total: 5000, tax: 400, discount: 100, lines: s.tillLines()},
		// Not a till sale.
		"web": {origin: integrationsDomain.OriginWooCommerce, total: 2943, tax: 243, discount: 327, lines: s.tillLines()},
	}
	s.seed(t, seeds)
	s.invoice(t, seeds["invoiced"].id, "2026-0901", false)
	s.invoice(t, seeds["posted"].id, "2026-0902", true)

	outbox := repositories.NewOutboxRepository(s.db)
	codes := apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(s.db), repositories.NewExternalTaxClassLinkRepo(s.db),
		postingapp.NewOrderProblems(repositories.NewPostingRepo(s.db), outbox, nil))
	uc := appoms.NewSpreadPOSDiscountsUseCase(s.db, s.orders, s.lines, codes, outbox)
	numbers := func(os []appoms.POSDiscountOrder) map[string]appoms.POSDiscountStatus {
		out := map[string]appoms.POSDiscountStatus{}
		for _, o := range os {
			out[o.Number] = o.Status
		}
		return out
	}

	dry, err := uc.Execute(s.ctx, appoms.SpreadPOSDiscountsInput{})
	require.NoError(t, err)
	assert.False(t, dry.Applied)
	assert.Equal(t, 5, dry.Processed)
	assert.Equal(t, map[string]appoms.POSDiscountStatus{"a": appoms.POSDiscountRepairable, "b": appoms.POSDiscountRepairable}, numbers(dry.Orders))
	assert.Equal(t, map[string]appoms.POSDiscountStatus{"invoiced": appoms.POSDiscountInvoiced, "posted": appoms.POSDiscountPosted,
		"unclear": appoms.POSDiscountStillOff}, numbers(dry.Skipped))
	assert.Empty(t, dry.NextCursor)
	assert.Equal(t, int64(1090), s.linesOf(t, seeds["a"].id)[0].TotalMinorUnits, "a dry run writes nothing")
	discountEvents := `SELECT count(*) FROM outbox_messages WHERE subject = 'oms.sales_order.discount_spread' AND payload->>'tenant_id' = ?`
	assert.Zero(t, s.count(t, discountEvents, s.tid))

	// A caller that gave up and called again while the first still runs.
	var results [2]*appoms.SpreadPOSDiscountsResult
	var errs [2]error
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = uc.Execute(s.ctx, appoms.SpreadPOSDiscountsInput{Apply: true})
		}()
	}
	wg.Wait()
	repaired := 0
	for i := range results {
		require.NoError(t, errs[i])
		assert.Empty(t, results[i].Errors)
		for _, o := range results[i].Orders {
			assert.Equal(t, appoms.POSDiscountRepaired, o.Status)
			repaired++
		}
		assert.Len(t, results[i].Skipped, 3, "invoiced, posted and unclear are left alone, applied or not")
	}
	assert.Equal(t, 2, repaired, "each order spread once")
	assert.Equal(t, int64(2), s.count(t, discountEvents, s.tid))
	assert.Equal(t, int64(4), s.count(t, `SELECT count(*) FROM outbox_messages WHERE subject = 'oms.sales_order_line_item.updated'
		AND payload->'data'->>'reason' = 'discount_spread' AND payload->>'tenant_id' = ?`, s.tid))

	for _, name := range []string{"a", "b"} {
		ls := s.linesOf(t, seeds[name].id)
		require.Len(t, ls, 2)
		assert.Equal(t, [2]int64{981, 81}, [2]int64{ls[0].TotalMinorUnits, ls[0].TotalTaxMinorUnits}, name)
		assert.Equal(t, [2]int64{1962, 162}, [2]int64{ls[1].TotalMinorUnits, ls[1].TotalTaxMinorUnits}, name)
		assert.Equal(t, int64(1090), ls[0].SubtotalMinorUnits, "the price before discount stays")
	}
	for _, name := range []string{"invoiced", "posted", "unclear", "web"} {
		assert.Equal(t, int64(1090), s.linesOf(t, seeds[name].id)[0].TotalMinorUnits, name)
	}
	assert.Equal(t, int64(0), s.count(t, `SELECT count(*) FROM sales_orders WHERE tenant_id = ? AND (total_minor_units, tax_total_minor_units) <> (2943, 243)
		AND number IN ('a', 'b')`, s.tid), "totals and VAT totals stay")
	assert.Zero(t, s.count(t, `SELECT count(*) FROM stock_movements WHERE tenant_id = ?`, s.tid), "no stock moves")

	again, err := uc.Execute(s.ctx, appoms.SpreadPOSDiscountsInput{Apply: true})
	require.NoError(t, err)
	assert.Empty(t, again.Orders, "nothing left to spread")
	assert.Len(t, again.Skipped, 3)
}

// The batch query pages by id with its cursor and names each order's
// invoice and posting.
func TestListUnspreadPOSDiscounts_Integration_pagesByCursor(t *testing.T) {
	t.Parallel()
	s := newOffTotalShop(t)
	seeds := map[string]*offTotalSeed{}
	for _, name := range []string{"p1", "p2", "p3"} {
		seeds[name] = &offTotalSeed{origin: integrationsDomain.OriginPOS, total: 2943, tax: 243, discount: 327, lines: s.tillLines()}
	}
	s.seed(t, seeds)
	s.invoice(t, seeds["p2"].id, "2026-0903", true)

	var seen []string
	posted := map[string]bool{}
	cursor := ""
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		for range 10 {
			page, err := s.orders.ListUnspreadPOSDiscounts(ctx, cursor, 2, 1)
			if err != nil || len(page) == 0 {
				return err
			}
			require.NotEmpty(t, page[0].Order.ID)
			seen = append(seen, page[0].Order.Number)
			posted[page[0].Order.Number] = page[0].Posted && page[0].Invoiced
			cursor = page[0].Order.ID
		}
		return nil
	}))
	assert.ElementsMatch(t, []string{"p1", "p2", "p3"}, seen)
	assert.Len(t, seen, 3, "each once")
	assert.Equal(t, map[string]bool{"p1": false, "p2": true, "p3": false}, posted)
}

// The list of orders that don't add up leaves out the known cases and
// pages by id; the VAT check finds VAT that does not add up.
func TestListOrdersOffTotal_Integration(t *testing.T) {
	t.Parallel()
	s := newOffTotalShop(t)
	before := omsDomain.PartialPOSLinesBefore.Add(-24 * time.Hour)
	seeds := map[string]*offTotalSeed{
		"discount": {origin: integrationsDomain.OriginPOS, total: 2943, tax: 243, discount: 327, lines: s.tillLines()},
		"fine":     {origin: integrationsDomain.OriginPOS, total: 3270, tax: 270, lines: s.tillLines()},
		"cent":     {origin: integrationsDomain.OriginPOS, total: 3272, tax: 270, lines: s.tillLines()},
		"web":      {origin: integrationsDomain.OriginWooCommerce, total: 4000, tax: 270, lines: s.tillLines()},
		"vat":      {origin: integrationsDomain.OriginWooCommerce, total: 3270, tax: 300, lines: s.tillLines()},
		// Left as they are.
		"zero":      {origin: integrationsDomain.OriginWooCommerce, total: 0, lines: s.tillLines()},
		// Its refund lines (negative quantities) were not kept.
		"return":    {origin: integrationsDomain.OriginWooCommerce, total: -3270, tax: -270},
		"oldShort":  {origin: integrationsDomain.OriginPOS, total: 4000, tax: 270, at: before, lines: s.tillLines()},
		"oldOver":   {origin: integrationsDomain.OriginPOS, total: 3000, tax: 270, at: before, lines: s.tillLines()},
		"newShort":  {origin: integrationsDomain.OriginPOS, total: 4000, tax: 270, lines: s.tillLines()},
	}
	s.seed(t, seeds)

	list := func(check omsDomain.OffTotalCheck, limit int) []string {
		var names []string
		cursor := ""
		require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
			for range 20 {
				page, err := s.orders.ListOrdersOffTotal(ctx, check, cursor, 2, limit)
				if err != nil {
					return err
				}
				for _, o := range page {
					names = append(names, o.Number)
					cursor = o.ID
				}
				if len(page) < limit {
					return nil
				}
			}
			return nil
		}))
		return names
	}
	totals := list(omsDomain.OffTotalCheckTotal, 2)
	assert.ElementsMatch(t, []string{"discount", "web", "oldOver", "newShort"}, totals)
	assert.Len(t, totals, 4, "each once over the pages")
	assert.ElementsMatch(t, []string{"discount", "vat"}, list(omsDomain.OffTotalCheckVAT, 50), "the discount left on the order holds VAT too")

	var one []omsDomain.OrderOffTotal
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var err error
		one, err = s.orders.ListOrdersOffTotal(ctx, omsDomain.OffTotalCheckTotal, "", 2, 50)
		return err
	}))
	for _, o := range one {
		if o.Number == "discount" {
			assert.Equal(t, omsDomain.OrderOffTotal{ID: seeds["discount"].id, Number: "discount", Origin: "pos", CurrencyCode: "EUR", OccurredAt: o.OccurredAt,
				TotalMinorUnits: 2943, LinesTotalMinorUnits: 3270, TaxTotalMinorUnits: 243, LinesTaxMinorUnits: 270, DiscountTotalMinorUnits: 327}, o)
		}
	}

	// The use case pages with its cursor.
	uc := appoms.NewListOrdersOffTotalUseCase(s.db, s.orders)
	first, err := uc.Execute(s.ctx, appoms.ListOrdersOffTotalInput{Limit: 3})
	require.NoError(t, err)
	require.Len(t, first.Orders, 3)
	require.NotEmpty(t, first.NextCursor)
	rest, err := uc.Execute(s.ctx, appoms.ListOrdersOffTotalInput{Cursor: first.NextCursor, Limit: 3})
	require.NoError(t, err)
	assert.Len(t, rest.Orders, 1)
	assert.Empty(t, rest.NextCursor)
}
