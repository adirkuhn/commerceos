//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	channelsapp "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	invapp "github.com/adirkuhn/commerceos/application/inventory"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	pmsapp "github.com/adirkuhn/commerceos/application/pms"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	procurementapp "github.com/adirkuhn/commerceos/application/procurement"
	taxapp "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The cross-source matrix, catalog side: products/SKUs (a web shop's
// product import, a purchase line's "create product"), sales orders (web
// shop, bol, the till) and ledger accounts (a bookkeeping import against
// the chart set up and accounts made by hand).

const catalogSecret = "matrix-catalog-secret"

// --- stand-in web shop and bol ---

// matrixWoo is one web shop's products and orders; the methods the
// imports do not call stay on the nil interface and would panic.
type matrixWoo struct {
	integrationsDomain.WooClient
	products []integrationsDomain.WooProduct
	orders   []integrationsDomain.WooOrder
}

func (w *matrixWoo) ListCategories(context.Context) ([]integrationsDomain.WooCategory, error) {
	return nil, nil
}
func (w *matrixWoo) GetProductUnits(context.Context) (string, string, error) { return "", "", nil }
func (w *matrixWoo) ListTaxRates(context.Context) ([]integrationsDomain.WooTaxRate, error) {
	return nil, nil
}
func (w *matrixWoo) ListProducts(_ context.Context, page, _ int) ([]integrationsDomain.WooProduct, error) {
	if page > 1 {
		return nil, nil
	}
	return w.products, nil
}
func (w *matrixWoo) ListOrders(_ context.Context, page, _ int, _ *time.Time) ([]integrationsDomain.WooOrder, error) {
	if page > 1 {
		return nil, nil
	}
	return w.orders, nil
}
func (w *matrixWoo) GetOrder(_ context.Context, id string) (*integrationsDomain.WooOrder, error) {
	for _, o := range w.orders {
		if strconv.Itoa(o.ID) == id {
			return &o, nil
		}
	}
	return nil, fmt.Errorf("no order %s", id)
}

// matrixWooShops are the web shops by store URL.
type matrixWooShops map[string]*matrixWoo

func (s matrixWooShops) NewClient(storeURL, _, _ string) (integrationsDomain.WooClient, error) {
	return s[storeURL], nil
}

type matrixBol struct {
	integrationsDomain.BolClient
	orders []integrationsDomain.BolOrder
}

func (b *matrixBol) ListOrders(_ context.Context, page int, _ string) ([]integrationsDomain.BolOrder, error) {
	if page > 1 {
		return nil, nil
	}
	return b.orders, nil
}
func (b *matrixBol) GetOrder(_ context.Context, id string) (*integrationsDomain.BolOrder, error) {
	for _, o := range b.orders {
		if o.OrderID == id {
			return &o, nil
		}
	}
	return nil, fmt.Errorf("no bol order %s", id)
}

type matrixBolFactory struct{ client *matrixBol }

func (f matrixBolFactory) NewClient(string, string) (integrationsDomain.BolClient, error) {
	return f.client, nil
}

type noStock struct{}

func (noStock) Execute(context.Context, invapp.RecordStockMovementInput) (*invDomain.StockMovement, error) {
	return &invDomain.StockMovement{}, nil
}

type noMedia struct{}

func (noMedia) Execute(context.Context, pmsapp.UploadMediaInput) (*pmsDomain.Media, error) {
	return &pmsDomain.Media{}, nil
}

// matrixConnection stores a connection whose secret the imports can open.
func matrixConnection(t *testing.T, db *gorm.DB, ctx context.Context, provider integrationsDomain.Provider, storeURL string) string {
	t.Helper()
	sealed, err := crypto.Encrypt(catalogSecret, "cs")
	require.NoError(t, err)
	now := time.Now()
	conn := &integrationsDomain.Connection{Provider: provider, StoreURL: integrationsDomain.StoreURL(storeURL), ConsumerKey: "ck",
		ConsumerSecretEncrypted: sealed, Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		conn.TenantID = tenant.IDFromContext(ctx)
		return repositories.NewConnectionRepo(db).Create(ctx, conn)
	}))
	return conn.ID
}

func countRows(t *testing.T, db *gorm.DB, ctx context.Context, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return tx(ctx).Raw(q, args...).Scan(&n).Error
	}))
	return n
}

// --- products / SKUs ---

type productMatrixEnv struct {
	t           *testing.T
	db          *gorm.DB
	ctx         context.Context
	warehouseID string
	shops       matrixWooShops
	conns       map[string]string // store URL -> connection id
	poID        string
	lines       int
}

func newProductMatrixEnv(t *testing.T) *productMatrixEnv {
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	e := &productMatrixEnv{t: t, db: db, ctx: ctx, warehouseID: warehouseID, shops: matrixWooShops{}, conns: map[string]string{}}
	e.poID = seedPurchaseOrderForBookingDB(t, db, ctx, warehouseID)
	return e
}

// woo imports the product from the web shop at storeURL.
func (e *productMatrixEnv) woo(storeURL string, p integrationsDomain.WooProduct) {
	t := e.t
	if _, ok := e.conns[storeURL]; !ok {
		e.conns[storeURL] = matrixConnection(t, e.db, e.ctx, integrationsDomain.ProviderWooCommerce, storeURL)
		e.shops[storeURL] = &matrixWoo{}
	}
	e.shops[storeURL].products = []integrationsDomain.WooProduct{p}
	db := e.db
	skuRepo := repositories.NewSKURepo(db)
	outbox := &eventrecordtest.Outbox{}
	uc := channelsapp.NewImportWooProductsUseCase(db, repositories.NewConnectionRepo(db), e.shops, catalogSecret,
		repositories.NewCategoryRepo(db), repositories.NewProductRepo(db), repositories.NewVariantRepo(db), skuRepo,
		repositories.NewProductChannelListingRepo(db), repositories.NewSyncLogRepo(db), noStock{}, noMedia{},
		repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db), outbox,
	).WithDedupe(pmsapp.SKUFinder{Store: skuRepo})
	res, err := uc.Execute(e.ctx, channelsapp.ImportWooProductsInput{ConnectionID: e.conns[storeURL], DefaultWarehouseID: e.warehouseID, DefaultCurrency: "EUR"})
	require.NoError(t, err)
	require.Empty(t, res.Errors)
}

// purchaseLine adds a purchase line and makes its product ("create
// product and link"), returning the line.
func (e *productMatrixEnv) purchaseLine(name, skuCode, barcode string) string {
	line, err := e.tryPurchaseLine(name, skuCode, barcode)
	require.NoError(e.t, err)
	return line
}

func (e *productMatrixEnv) tryPurchaseLine(name, skuCode, barcode string) (string, error) {
	t := e.t
	db := e.db
	e.lines++
	var lineID string
	require.NoError(t, tenant.WithTenant(e.ctx, db, func(ctx context.Context) error {
		li := &procurementDomain.PurchaseOrderLineItem{TenantID: tenant.IDFromContext(ctx), PurchaseOrderID: e.poID,
			RawDescription: fmt.Sprintf("%s (%d)", name, e.lines), Quantity: 1, UnitsPerPurchasedItem: 1,
			LineType: procurementDomain.LineItemTypeProduct, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if err := repositories.NewPurchaseOrderLineItemRepo(db).Create(ctx, li); err != nil {
			return err
		}
		lineID = li.ID
		return nil
	}))
	outbox := repositories.NewOutboxRepository(db)
	productRepo, variantRepo, skuRepo := repositories.NewProductRepo(db), repositories.NewVariantRepo(db), repositories.NewSKURepo(db)
	link := procurementapp.NewLinkLineItemToSKUUseCase(db, repositories.NewPurchaseOrderRepo(db), repositories.NewPurchaseOrderLineItemRepo(db),
		repositories.NewSupplierProductAliasRepo(db), outbox)
	uc := procurementapp.NewCreateProductAndLinkLineItemUseCase(
		pmsapp.NewCreateProductUseCase(db, productRepo, outbox),
		pmsapp.NewCreateVariantUseCase(db, productRepo, variantRepo, outbox),
		pmsapp.NewCreateSKUUseCase(db, variantRepo, skuRepo, repositories.NewSKUPriceHistoryRepo(db), outbox),
		link,
	).WithDedupe(pmsapp.NewFindSKUUseCase(db, skuRepo))
	_, err := uc.Execute(e.ctx, procurementapp.CreateProductAndLinkLineItemInput{LineItemID: lineID, ProductName: name,
		SKUCode: skuCode, Barcode: barcode, PriceMinorUnits: 450, CurrencyCode: "EUR"})
	return lineID, err
}

// skusNamed are the ids of the SKUs whose product has the name.
func (e *productMatrixEnv) skusNamed(name string) []string {
	var ids []string
	require.NoError(e.t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT s.id::text FROM skus s JOIN variants v ON v.id = s.variant_id
			JOIN products p ON p.id = v.product_id WHERE p.name = ? ORDER BY s.id`, name).Scan(&ids).Error
	}))
	return ids
}

func (e *productMatrixEnv) listedOn(storeURL, skuID string) bool {
	return countRows(e.t, e.db, e.ctx, `SELECT count(*) FROM product_channel_listings l
		JOIN variants v ON v.product_id = l.product_id JOIN skus s ON s.variant_id = v.id
		WHERE l.connection_id = ? AND s.id = ?`, e.conns[storeURL], skuID) > 0
}

func (e *productMatrixEnv) lineOn(lineID, skuID string) bool {
	return countRows(e.t, e.db, e.ctx, `SELECT count(*) FROM purchase_order_line_items WHERE id = ? AND sku_id = ?`, lineID, skuID) > 0
}

func TestDedupeMatrix_Products(t *testing.T) {
	t.Parallel()
	const (
		shopA = "https://shop-a.example"
		shopB = "https://shop-b.example"
		name  = "Honey 500 g"
	)
	// One real product as each source names it: the web shop with its SKU
	// code written one way, the supplier's line another way, both with the
	// same barcode.
	wooProduct := func(id string) integrationsDomain.WooProduct {
		return integrationsDomain.WooProduct{ID: id, Name: name, SKU: "honey-500", GTIN: "8712345678906", Status: "publish",
			Type: "simple", RegularPrice: "4.50"}
	}
	type source struct {
		name    string
		deliver func(e *productMatrixEnv) func(skuID string) bool
	}
	woo := func(storeURL, id string) source {
		return source{name: "web shop " + storeURL, deliver: func(e *productMatrixEnv) func(string) bool {
			e.woo(storeURL, wooProduct(id))
			return func(sku string) bool { return e.listedOn(storeURL, sku) }
		}}
	}
	purchase := source{name: "purchase line", deliver: func(e *productMatrixEnv) func(string) bool {
		line := e.purchaseLine(name, "HONEY500", "8712345678906")
		return func(sku string) bool { return e.lineOn(line, sku) }
	}}
	pairs := [][2]source{
		{woo(shopA, "101"), purchase},
		{purchase, woo(shopA, "101")},
		{woo(shopA, "101"), woo(shopA, "101")},
		{woo(shopA, "101"), woo(shopB, "202")},
		{woo(shopB, "202"), woo(shopA, "101")},
		{purchase, purchase},
	}
	for _, p := range pairs {
		t.Run(p[0].name+" then "+p[1].name, func(t *testing.T) {
			t.Parallel()
			e := newProductMatrixEnv(t)
			firstKey := p[0].deliver(e)
			secondKey := p[1].deliver(e)
			skus := e.skusNamed(name)
			require.Len(t, skus, 1, "one product for the one real product")
			assert.True(t, firstKey(skus[0]), "%s's link is on it", p[0].name)
			assert.True(t, secondKey(skus[0]), "%s's link is on it", p[1].name)
		})
	}

	// Look-alikes: the same name with other SKU codes and no barcode are
	// two products. A purchase line's "create product" does not make a
	// second product of a name the shop has (product names are unique
	// here, as when made by hand): it is refused, never linked, so the
	// shop links the line to the right product itself.
	t.Run("same name, other SKU codes: both kept", func(t *testing.T) {
		t.Parallel()
		e := newProductMatrixEnv(t)
		e.woo(shopA, integrationsDomain.WooProduct{ID: "301", Name: "Jam", SKU: "jam-strawberry", Status: "publish", Type: "simple", RegularPrice: "3.00"})
		e.woo(shopB, integrationsDomain.WooProduct{ID: "401", Name: "Jam", SKU: "jam-cherry", Status: "publish", Type: "simple", RegularPrice: "3.00"})
		assert.Len(t, e.skusNamed("Jam"), 2)
		line, err := e.tryPurchaseLine("Jam", "JAM-APRICOT", "")
		assert.ErrorIs(t, err, pmsDomain.ErrDuplicateSlug)
		assert.Len(t, e.skusNamed("Jam"), 2)
		assert.Equal(t, 0, countRows(t, e.db, e.ctx, `SELECT count(*) FROM purchase_order_line_items WHERE id = ? AND sku_id IS NOT NULL`, line), "not linked to a look-alike")
	})

	// A web shop product with neither a SKU code nor a barcode has only its
	// name to go by; a name alone is never linked automatically (it is
	// only proposed in the duplicates list), so two shops make two.
	t.Run("no SKU code and no barcode: a product per shop, proposed as a pair", func(t *testing.T) {
		t.Parallel()
		e := newProductMatrixEnv(t)
		e.woo(shopA, integrationsDomain.WooProduct{ID: "501", Name: "Gift box", Status: "publish", Type: "simple", RegularPrice: "9.00"})
		e.woo(shopA, integrationsDomain.WooProduct{ID: "501", Name: "Gift box", Status: "publish", Type: "simple", RegularPrice: "9.00"})
		require.Len(t, e.skusNamed("Gift box"), 1, "the same shop twice: its listing finds it")
		e.woo(shopB, integrationsDomain.WooProduct{ID: "601", Name: "Gift box", Status: "publish", Type: "simple", RegularPrice: "9.00"})
		assert.Len(t, e.skusNamed("Gift box"), 2)
	})
}

// --- sales orders ---

// An order belongs to the one channel it was placed in, so the same real
// order never reaches the shop from two sources: each source is checked
// against itself (its origin and connection), and the same order number
// from two sources or two shops is two orders.

type orderMatrixEnv struct {
	t           *testing.T
	db          *gorm.DB
	ctx         context.Context
	warehouseID string
	shops       matrixWooShops
	bol         *matrixBol
	conns       map[string]string
}

func newOrderMatrixEnv(t *testing.T) *orderMatrixEnv {
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	return &orderMatrixEnv{t: t, db: db, ctx: ctx, warehouseID: warehouseID, shops: matrixWooShops{}, bol: &matrixBol{}, conns: map[string]string{}}
}

func (e *orderMatrixEnv) deps() (*repositories.SalesOrderRepo, *appintegrations.SalesOrderOrigins, *invapp.AllocateSaleStockUseCase, *appoms.UpdateSalesOrderUseCase, *taxapp.SalesLineCodes) {
	db := e.db
	outbox := repositories.NewOutboxRepository(db)
	movementRepo, batchRepo := repositories.NewStockMovementRepo(db), repositories.NewBatchRepo(db)
	salesOrderRepo := repositories.NewSalesOrderRepo(db)
	origins := appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db))
	allocate := invapp.NewAllocateSaleStockUseCase(db, movementRepo, batchRepo, outbox)
	update := appoms.NewUpdateSalesOrderUseCase(db, salesOrderRepo, origins, repositories.NewSalesOrderLineItemRepo(db),
		repositories.NewSalesOrderLineItemStockMovementRepo(db), repositories.NewSKURepo(db), allocate, noStock{}, outbox)
	codes := taxapp.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db),
		apposting.NewOrderProblems(repositories.NewPostingRepo(db), outbox, nil))
	return salesOrderRepo, origins, allocate, update, codes
}

func (e *orderMatrixEnv) woo(storeURL string, number int) {
	t := e.t
	if _, ok := e.conns[storeURL]; !ok {
		e.conns[storeURL] = matrixConnection(t, e.db, e.ctx, integrationsDomain.ProviderWooCommerce, storeURL)
		e.shops[storeURL] = &matrixWoo{}
	}
	e.shops[storeURL].orders = []integrationsDomain.WooOrder{{ID: number, Number: strconv.Itoa(number), OrderKey: fmt.Sprintf("wc_order_%d", number),
		Status: "processing", Currency: "EUR", Total: "0.00", TotalTax: "0.00", DateCreated: "2026-11-02T10:00:00", DateModified: "2026-11-02T10:00:00"}}
	db := e.db
	orders, origins, allocate, update, codes := e.deps()
	uc := channelsapp.NewImportWooOrdersUseCase(db, repositories.NewConnectionRepo(db), e.shops, catalogSecret, orders, origins,
		repositories.NewSalesOrderLineItemRepo(db), repositories.NewSalesOrderLineItemStockMovementRepo(db), repositories.NewSKURepo(db),
		repositories.NewCustomerRepo(db), allocate, update, &eventrecordtest.Outbox{}, codes)
	res, err := uc.Execute(e.ctx, channelsapp.ImportWooOrdersInput{ConnectionID: e.conns[storeURL], DefaultWarehouseID: e.warehouseID})
	require.NoError(t, err)
	require.Empty(t, res.Errors)
}

func (e *orderMatrixEnv) bolOrder(number int) {
	t := e.t
	if _, ok := e.conns["bol"]; !ok {
		e.conns["bol"] = matrixConnection(t, e.db, e.ctx, integrationsDomain.ProviderBol, "")
	}
	e.bol.orders = []integrationsDomain.BolOrder{{OrderID: strconv.Itoa(number), OrderPlacedAt: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
		OrderItems: []integrationsDomain.BolOrderItem{{OrderItemID: "i1", Title: "Example item", Quantity: 1, UnitPriceMinorUnits: 450}}}}
	db := e.db
	orders, origins, allocate, update, codes := e.deps()
	uc := channelsapp.NewImportBolOrdersUseCase(db, repositories.NewConnectionRepo(db), matrixBolFactory{e.bol}, catalogSecret, orders, origins,
		repositories.NewSalesOrderLineItemRepo(db), repositories.NewSalesOrderLineItemStockMovementRepo(db), repositories.NewSKURepo(db),
		allocate, update, &eventrecordtest.Outbox{}, codes)
	res, err := uc.Execute(e.ctx, channelsapp.ImportBolOrdersInput{ConnectionID: e.conns["bol"], DefaultWarehouseID: e.warehouseID})
	require.NoError(t, err)
	require.Empty(t, res.Errors)
}

func (e *orderMatrixEnv) pos(number int) {
	db := e.db
	orders, origins, allocate, _, codes := e.deps()
	uc := appoms.NewReceivePOSSalesOrderUseCase(db, orders, origins, repositories.NewSalesOrderLineItemRepo(db),
		repositories.NewSalesOrderLineItemStockMovementRepo(db), repositories.NewSalesOrderPaymentRepo(db), repositories.NewSKURepo(db),
		allocate, &eventrecordtest.Outbox{}, codes)
	_, err := uc.Execute(e.ctx, appoms.ReceivePOSSalesOrderInput{ExternalOrderID: strconv.Itoa(number), WarehouseID: e.warehouseID,
		CurrencyCode: "EUR", OccurredAt: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
		LineItems: []appoms.ReceivePOSSalesOrderLineItemInput{{Name: "Example item", Quantity: 1}}})
	require.NoError(e.t, err)
}

func (e *orderMatrixEnv) orders() int {
	return countRows(e.t, e.db, e.ctx, `SELECT count(*) FROM sales_orders`)
}

func TestDedupeMatrix_SalesOrders(t *testing.T) {
	t.Parallel()
	const shopA, shopB = "https://shop-a.example", "https://shop-b.example"
	sources := []struct {
		name    string
		deliver func(e *orderMatrixEnv)
	}{
		{"web shop", func(e *orderMatrixEnv) { e.woo(shopA, 1001) }},
		{"bol", func(e *orderMatrixEnv) { e.bolOrder(1001) }},
		{"till", func(e *orderMatrixEnv) { e.pos(1001) }},
	}
	for _, s := range sources {
		t.Run(s.name+" twice", func(t *testing.T) {
			t.Parallel()
			e := newOrderMatrixEnv(t)
			s.deliver(e)
			s.deliver(e)
			assert.Equal(t, 1, e.orders(), "the same order twice is one order")
			assert.Equal(t, 1, countRows(t, e.db, e.ctx, `SELECT count(*) FROM sales_order_origins WHERE external_order_id = '1001'`))
		})
	}
	// Look-alikes: order #1001 of two web shops, of bol and of the till
	// are four different orders.
	t.Run("the same number from every source and two shops: all kept", func(t *testing.T) {
		t.Parallel()
		e := newOrderMatrixEnv(t)
		e.woo(shopA, 1001)
		e.woo(shopB, 1001)
		e.bolOrder(1001)
		e.pos(1001)
		assert.Equal(t, 4, e.orders())
	})
}

// --- ledger accounts ---

type ledgerMatrixEnv struct {
	t    *testing.T
	shop importTestShop
}

// newLedgerMatrixEnv is a shop with the chart set up and a bookkeeping
// import whose books hold accounts (beside the three the stand-in's
// documents book on).
func newLedgerMatrixEnv(t *testing.T, accounts string) *ledgerMatrixEnv {
	srv := standInBooks(t, standInBooksOptions{Lists: map[string]string{
		"/100/ledger_accounts.json": `[{"id": 1, "name": "Omzet diensten", "account_type": "revenue", "account_id": "8100"},
			{"id": 2, "name": "Advertenties", "account_type": "expenses", "account_id": "4710"},
			{"id": 3, "name": "Computers", "account_type": "non_current_assets", "account_id": "0110"}` + accounts + `]`,
	}})
	t.Cleanup(srv.Close)
	return &ledgerMatrixEnv{t: t, shop: newImportShop(t, srv, time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))}
}

func (e *ledgerMatrixEnv) runImport() {
	_, err := e.shop.svc.Start(e.shop.ctx, "good-token", "100")
	require.NoError(e.t, err)
	require.NoError(e.t, e.shop.svc.RunDue(context.Background()))
	st, err := e.shop.svc.Status(e.shop.ctx)
	require.NoError(e.t, err)
	require.Equal(e.t, mbimport.Done, st.Job.State, st.Job.LastError)
}

func (e *ledgerMatrixEnv) byHand(code, name string, typ ledger.Type) (string, error) {
	a, err := appbookkeeping.NewLedgerAccountsUseCase(e.shop.db, repositories.NewLedgerRepo(e.shop.db), &eventrecordtest.Outbox{}).
		Create(e.shop.ctx, ledger.Draft{Code: code, Name: name, Type: typ})
	return a.ID, err
}

func (e *ledgerMatrixEnv) linked(source string) string {
	return e.shop.value(`SELECT target_id FROM moneybird_import_links WHERE kind = 'ledger_account' AND source_id = ?`, source)
}

func TestDedupeMatrix_LedgerAccounts(t *testing.T) {
	t.Parallel()
	t.Run("chart set up, then bookkeeping import", func(t *testing.T) {
		t.Parallel()
		// The chart's own account for a number, named as the books name it.
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		var code, rgs string
		for _, a := range plan {
			if a.Type == ledger.Expenses && a.Code != "" {
				code, rgs = a.Code, a.Taxonomy
				break
			}
		}
		require.NotEmpty(t, code)
		taxonomy := ""
		if rgs != "" {
			taxonomy = fmt.Sprintf(`, "taxonomy_item": {"code": %q}`, rgs)
		}
		e := newLedgerMatrixEnv(t, fmt.Sprintf(`, {"id": 4, "name": "Other wording", "account_type": "expenses", "account_id": %q%s}`, code, taxonomy))
		id := e.shop.value(`SELECT id::text FROM ledger_accounts WHERE code = ?`, code)
		before := e.shop.count(`SELECT count(*) FROM ledger_accounts`)
		e.runImport()
		assert.Equal(t, 1, e.shop.count(`SELECT count(*) FROM ledger_accounts WHERE code = ?`, code))
		assert.Equal(t, id, e.linked("4"), "the import's link points at the chart's account")
		assert.Equal(t, before+3, e.shop.count(`SELECT count(*) FROM ledger_accounts`), "only the three the chart lacked")
	})
	t.Run("hand-made, then bookkeeping import", func(t *testing.T) {
		t.Parallel()
		e := newLedgerMatrixEnv(t, `, {"id": 4, "name": "Example costs", "account_type": "expenses", "account_id": "4999"},
			{"id": 5, "name": "Example fees", "account_type": "expenses"}`)
		byNumber, err := e.byHand("4999", "Example costs", ledger.Expenses)
		require.NoError(t, err)
		byName, err := e.byHand("4998", "Example fees", ledger.Expenses)
		require.NoError(t, err)
		e.runImport()
		assert.Equal(t, byNumber, e.linked("4"), "by number")
		assert.Equal(t, byName, e.linked("5"), "by name within the type")
		assert.Equal(t, 1, e.shop.count(`SELECT count(*) FROM ledger_accounts WHERE name = 'Example fees'`))
	})
	t.Run("bookkeeping import twice", func(t *testing.T) {
		t.Parallel()
		e := newLedgerMatrixEnv(t, `, {"id": 4, "name": "Example costs", "account_type": "expenses", "account_id": "4999"}`)
		e.runImport()
		n := e.shop.count(`SELECT count(*) FROM ledger_accounts`)
		e.runImport()
		assert.Equal(t, n, e.shop.count(`SELECT count(*) FROM ledger_accounts`))
		assert.Equal(t, 1, e.shop.count(`SELECT count(*) FROM ledger_accounts WHERE code = '4999'`))
	})
	t.Run("bookkeeping import, then hand-made with the same number: refused", func(t *testing.T) {
		t.Parallel()
		e := newLedgerMatrixEnv(t, `, {"id": 4, "name": "Example costs", "account_type": "expenses", "account_id": "4999"}`)
		e.runImport()
		_, err := e.byHand("4999", "Example costs", ledger.Expenses)
		assert.ErrorIs(t, err, ledger.ErrAccountCodeTaken)
		assert.Equal(t, 1, e.shop.count(`SELECT count(*) FROM ledger_accounts WHERE code = '4999'`))
	})
	// Look-alike: the same name of another type is another account.
	t.Run("same name, other type: both kept", func(t *testing.T) {
		t.Parallel()
		e := newLedgerMatrixEnv(t, `, {"id": 4, "name": "Example sundries", "account_type": "expenses", "account_id": "4888"}`)
		mine, err := e.byHand("8999", "Example sundries", ledger.Revenue)
		require.NoError(t, err)
		e.runImport()
		assert.Equal(t, 2, e.shop.count(`SELECT count(*) FROM ledger_accounts WHERE name = 'Example sundries'`))
		assert.NotEqual(t, mine, e.linked("4"))
	})
}
