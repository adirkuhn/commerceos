//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	appparties "github.com/adirkuhn/commerceos/application/parties"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/domain/incoming"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/parties"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The cross-source matrix, customers and suppliers: every source that
// creates them, each pair in both orders and each source twice, with the
// same real-world party; and two parties that only share a name, which
// stay two.

// matrixParty is one real-world party as each source tells it.
type matrixParty struct {
	company, email, vat string
	first, last         string
	// wooID is its customer account at the web shop.
	wooID int
}

var (
	harbourTrading = matrixParty{company: "Harbour Trading B.V.", email: "orders@harbour-trading.example.com", first: "Anna", last: "Kade", wooID: 77}
	// Same company name, another company.
	harbourTradingOther = matrixParty{company: "Harbour Trading B.V.", email: "info@other-harbour.example.com", first: "Bram", last: "Dijk", wooID: 78}
	harbourPaper        = matrixParty{company: "Harbour Paper B.V.", email: "billing@harbour-paper.example.com", vat: "NL123456782B01"}
	harbourPaperOther   = matrixParty{company: "Harbour Paper B.V.", email: "info@paper-two.example.com", vat: "NL004495445B01"}
)

type matrixCostLedger struct {
	uc *apppms.RecordCostLedgerMovementUseCase
}

func (a matrixCostLedger) Execute(ctx context.Context, in appinventory.CostLedgerMovementInput) error {
	return a.uc.Execute(ctx, apppms.RecordCostLedgerMovementInput{SKUID: in.SKUID, QuantityDelta: in.QuantityDelta,
		SourceType: pmsDomain.SKUCostPriceLedgerSourceType(in.SourceType), ReferenceType: in.ReferenceType, ReferenceID: in.ReferenceID,
		OccurredAt: in.OccurredAt})
}

// fakeWooStore is a web shop with customers and orders.
type fakeWooStore struct {
	integrationsDomain.WooClient
	customers []integrationsDomain.WooCustomer
	orders    []integrationsDomain.WooOrder
}

func (f *fakeWooStore) NewClient(string, string, string) (integrationsDomain.WooClient, error) {
	return f, nil
}
func (f *fakeWooStore) ListCustomers(_ context.Context, page, _ int) ([]integrationsDomain.WooCustomer, error) {
	if page > 1 {
		return nil, nil
	}
	return f.customers, nil
}
func (f *fakeWooStore) ListOrders(_ context.Context, page, _ int, _ *time.Time) ([]integrationsDomain.WooOrder, error) {
	if page > 1 {
		return nil, nil
	}
	return f.orders, nil
}

// partyMatrixEnv is a shop with every source of customers and suppliers
// wired as in production.
type partyMatrixEnv struct {
	t         *testing.T
	shop      importTestShop
	woo       *fakeWooStore
	conn      string
	warehouse string
	booksAs   string
	// books is the stand-in books the proxy answers with (restartBooks).
	books *httptest.Server
	// decide is how a party held for review is decided.
	decide   mbimport.Decision
	wooCust  *appchannels.ImportWooCustomersUseCase
	wooOrder *appchannels.ImportWooOrdersUseCase
	incoming *appincoming.Service
	po       *appprocurement.CreateSupplierAndAssignToPurchaseOrderUseCase
	orderN   int
	// contacts are the books' contact ids, by the party's email.
	contacts map[string]int
	// made: what the last delivery of a source made or used, by source.
	made map[string][]string
}

const wooSecret = "matrix-woo-secret"

// newPartyMatrixEnv: the books hold *books, as customers (contacts no
// document names) or as suppliers (named on a purchase invoice each).
func newPartyMatrixEnv(t *testing.T, kind string) *partyMatrixEnv {
	e := &partyMatrixEnv{t: t, booksAs: kind, decide: mbimport.DecideMerge, made: map[string][]string{}, contacts: map[string]int{}}
	// The importer reads a proxy; each import's records are a stand-in of
	// their own behind it (restartBooks).
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.books.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	e.restartBooks(nil)
	e.shop = newImportShop(t, proxy, time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))
	db := e.shop.db
	outbox := e.shop.outbox

	e.woo = &fakeWooStore{}
	sealed, err := crypto.Encrypt(wooSecret, "cs")
	require.NoError(t, err)
	now := time.Now()
	conn := &integrationsDomain.Connection{Provider: integrationsDomain.ProviderWooCommerce, StoreURL: "https://shop.example.com",
		ConsumerKey: "ck", ConsumerSecretEncrypted: sealed, Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, tenant.WithTenant(e.shop.ctx, db, func(ctx context.Context) error {
		conn.TenantID = tenant.IDFromContext(ctx)
		return repositories.NewConnectionRepo(db).Create(ctx, conn)
	}))
	e.conn = conn.ID
	_, e.warehouse = seedProductSKUWarehouse(t, db, e.shop.ctx)

	customerRepo := repositories.NewCustomerRepo(db)
	customerParties := appparties.Finder{Kind: parties.Customer, Store: repositories.NewPartyRepo(db)}
	connRepo := repositories.NewConnectionRepo(db)
	e.wooCust = appchannels.NewImportWooCustomersUseCase(db, connRepo, e.woo, wooSecret, customerRepo, outbox).WithParties(customerParties)

	skuRepo := repositories.NewSKURepo(db)
	stockMovementRepo := repositories.NewStockMovementRepo(db)
	batchRepo := repositories.NewBatchRepo(db)
	salesOrderRepo := repositories.NewSalesOrderRepo(db)
	lineRepo := repositories.NewSalesOrderLineItemRepo(db)
	linkRepo := repositories.NewSalesOrderLineItemStockMovementRepo(db)
	origins := appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db))
	ob := repositories.NewOutboxRepository(db)
	costLedger := matrixCostLedger{uc: apppms.NewRecordCostLedgerMovementUseCase(db, skuRepo, repositories.NewSKUCostPriceLedgerRepo(db),
		appinventory.NewListBatchesUseCase(db, batchRepo, stockMovementRepo, repositories.NewWarehouseRepo(db)))}
	recorder := appinventory.NewRecordStockMovementUseCase(db, stockMovementRepo, ob, costLedger)
	allocate := appinventory.NewAllocateSaleStockUseCase(db, stockMovementRepo, batchRepo, ob)
	e.wooOrder = appchannels.NewImportWooOrdersUseCase(db, connRepo, e.woo, wooSecret, salesOrderRepo, origins, lineRepo, linkRepo, skuRepo,
		customerRepo, allocate, appoms.NewUpdateSalesOrderUseCase(db, salesOrderRepo, origins, lineRepo, linkRepo, skuRepo, allocate, recorder, ob), ob,
		apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db),
			apposting.NewOrderProblems(repositories.NewPostingRepo(db), ob, nil)),
	).WithParties(customerParties)

	supplierRepo := repositories.NewSupplierRepo(db)
	incomingRepo := repositories.NewIncomingDocumentRepo(db)
	createSupplier := appsuppliers.NewCreateSupplierUseCase(db, supplierRepo, outbox)
	e.incoming = appincoming.NewService(db, incomingRepo, repositories.NewVATCodeRepo(db), repositories.NewTenantSettingsRepo(db),
		storage.NewLocalStorage(t.TempDir(), "http://files.example.com"), outbox).
		WithReading(incomingRepo, incomingRepo, supplierRepo, createSupplier).
		WithSupplierMatching(appparties.Finder{Kind: parties.Supplier, Store: repositories.NewPartyRepo(db)})
	e.po = appprocurement.NewCreateSupplierAndAssignToPurchaseOrderUseCase(db, supplierRepo, createSupplier,
		repositories.NewPurchaseOrderRepo(db), repositories.NewPurchaseOrderLineItemRepo(db), repositories.NewSupplierProductAliasRepo(db), outbox)
	return e
}

// restartBooks puts a stand-in books holding the parties behind the proxy,
// as customers (contacts no document names) or suppliers (each named on a
// purchase invoice).
func (e *partyMatrixEnv) restartBooks(ps []matrixParty) {
	t := e.t
	var contacts, purchases []string
	lists := map[string]string{}
	for i, p := range ps {
		id := e.contactID(p)
		c := fmt.Sprintf(`{"id": %d, "company_name": %q, "email": %q, "tax_number": %q, "firstname": %q, "lastname": %q, "country": "NL"}`,
			id, p.company, p.email, p.vat, p.first, p.last)
		lists[fmt.Sprintf("/100/contacts/%d.json", id)] = c
		if e.booksAs == mbimport.PartyCustomer {
			contacts = append(contacts, c)
			continue
		}
		purchases = append(purchases, fmt.Sprintf(`{"id": %d, "contact_id": %d, "reference": "HP-%d", "date": "2026-02-03", "due_date": "2026-03-03",
			"state": "open", "currency": "EUR", "details": [{"ledger_account_id": 2, "tax_rate_id": 22, "amount_decimal": "1", "description": "Paper", "price": "100"}],
			"attachments": []}`, 100+id, id, i))
	}
	srv := standInBooks(t, standInBooksOptions{Synced: map[string][]string{
		"sales_invoices": {}, "documents/purchase_invoices": purchases, "documents/receipts": {}, "contacts": contacts, "financial_mutations": {},
	}, Lists: lists})
	t.Cleanup(srv.Close)
	e.books = srv
}

// contactID is the party's contact id in the books: one per party.
func (e *partyMatrixEnv) contactID(p matrixParty) int {
	if id, ok := e.contacts[p.email]; ok {
		return id
	}
	e.contacts[p.email] = 300 + len(e.contacts)
	return e.contacts[p.email]
}

// deliver lets one source bring the parties in.
func (e *partyMatrixEnv) deliver(source string, ps ...matrixParty) {
	t := e.t
	ctx := e.shop.ctx
	e.made[source] = nil
	switch source {
	case "bookkeeping import":
		e.restartBooks(ps)
		_, err := e.shop.svc.Start(ctx, "good-token", "100")
		require.NoError(t, err)
		require.NoError(t, e.shop.svc.RunDue(context.Background()))
		// A party held because only its name is the same: the shop
		// decides (e.decide), and the import goes on.
		st, err := e.shop.svc.Status(ctx)
		require.NoError(t, err)
		for _, rv := range st.Reviews {
			if rv.Pending() {
				_, err := e.shop.svc.Decide(ctx, rv.Kind, rv.SourceID, e.decide)
				require.NoError(t, err)
			}
		}
		_, err = e.shop.svc.Start(ctx, "good-token", "100")
		require.NoError(t, err)
		require.NoError(t, e.shop.svc.RunDue(context.Background()))
		st, err = e.shop.svc.Status(ctx)
		require.NoError(t, err)
		require.Equal(t, mbimport.Done, st.Job.State, st.Job.LastError)
		for i := range ps {
			id := e.shop.value(`SELECT target_id FROM moneybird_import_links WHERE kind = ? AND source_id = ?`, e.booksAs, fmt.Sprint(e.contactID(ps[i])))
			e.made[source] = append(e.made[source], id)
		}
	case "web shop customers":
		e.woo.customers = nil
		for _, p := range ps {
			e.woo.customers = append(e.woo.customers, integrationsDomain.WooCustomer{ID: p.wooID, Email: p.email, FirstName: p.first, LastName: p.last,
				Billing: integrationsDomain.WooAddress{FirstName: p.first, LastName: p.last, Company: p.company, Email: p.email, Postcode: "1011 AB", Country: "NL"}})
		}
		res, err := e.wooCust.Execute(ctx, appchannels.ImportWooCustomersInput{ConnectionID: e.conn})
		require.NoError(t, err)
		require.Empty(t, res.Errors)
		for _, p := range ps {
			e.made[source] = append(e.made[source], e.wooCustomer(p.wooID))
		}
	case "web shop order buyer":
		e.woo.orders = nil
		for _, p := range ps {
			e.orderN++
			e.woo.orders = append(e.woo.orders, integrationsDomain.WooOrder{ID: 9000 + e.orderN, Number: fmt.Sprint(9000 + e.orderN), Status: "processing",
				CustomerID: p.wooID, Currency: "EUR", Total: "0.00", TotalTax: "0.00", DateCreated: "2026-12-01T10:00:00", DateModified: "2026-12-01T10:00:00",
				Billing: integrationsDomain.WooAddress{FirstName: p.first, LastName: p.last, Company: p.company, Email: p.email, Postcode: "1011 AB", Country: "NL"}})
		}
		res, err := e.wooOrder.Execute(ctx, appchannels.ImportWooOrdersInput{ConnectionID: e.conn, DefaultWarehouseID: e.warehouse})
		require.NoError(t, err)
		require.Empty(t, res.Errors)
		for _, o := range e.woo.orders {
			e.made[source] = append(e.made[source], e.shop.value(`SELECT COALESCE(o.customer_id::text, '') FROM sales_orders o
				JOIN sales_order_origins g ON g.sales_order_id = o.id WHERE g.external_order_id = ?`, fmt.Sprint(o.ID)))
		}
	case "document reading":
		for _, p := range ps {
			docID := e.readDocument(p)
			d, err := e.incoming.SupplierFromReading(ctx, docID, "")
			require.NoError(t, err)
			require.NotNil(t, d.SupplierID)
			e.made[source] = append(e.made[source], *d.SupplierID)
		}
	case "purchase order":
		for _, p := range ps {
			now := time.Now()
			po := procurementDomain.PurchaseOrder{Status: procurementDomain.PurchaseOrderStatusDraft, CurrencyCode: "EUR", CreatedAt: now, UpdatedAt: now}
			require.NoError(t, tenant.WithTenant(ctx, e.shop.db, func(ctx context.Context) error {
				po.TenantID = tenant.IDFromContext(ctx)
				return repositories.NewPurchaseOrderRepo(e.shop.db).Create(ctx, &po)
			}))
			got, err := e.po.Execute(ctx, appprocurement.CreateSupplierAndAssignToPurchaseOrderInput{PurchaseOrderID: po.ID, Name: p.company})
			require.NoError(t, err)
			require.NotNil(t, got.SupplierID)
			e.made[source] = append(e.made[source], *got.SupplierID)
		}
	default:
		t.Fatalf("no source %q", source)
	}
}

func (e *partyMatrixEnv) wooCustomer(wooID int) string {
	return e.shop.value(`SELECT COALESCE((SELECT id::text FROM customers WHERE woo_customer_id = ?),
		(SELECT entity_id::text FROM external_refs WHERE entity = 'customer' AND source = 'woocommerce' AND external_id = ?), '')`, wooID, fmt.Sprint(wooID))
}

func (e *partyMatrixEnv) partyIDs() []string {
	var ids []string
	table := "customers"
	if e.booksAs == mbimport.PartySupplier {
		table = "suppliers"
	}
	require.NoError(e.t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT id::text FROM ` + table + ` ORDER BY id`).Scan(&ids).Error
	}))
	return ids
}

// keyed says the source's link or id points at the party.
func (e *partyMatrixEnv) keyed(source string, p matrixParty, id string) bool {
	switch source {
	case "web shop customers", "web shop order buyer":
		if e.wooCustomer(p.wooID) != id {
			return false
		}
	}
	for _, m := range e.made[source] {
		if m == id {
			return true
		}
	}
	return false
}

type partyMatrixCase struct {
	kind    string
	sources []string
	same    matrixParty
	alike   [2]matrixParty
	// apart are the sources that tell look-alikes apart.
	apart []string
}

func TestDedupeMatrix_Parties(t *testing.T) {
	t.Parallel()
	cases := []partyMatrixCase{
		{kind: mbimport.PartyCustomer, sources: []string{"bookkeeping import", "web shop customers", "web shop order buyer"},
			same: harbourTrading, alike: [2]matrixParty{harbourTrading, harbourTradingOther},
			apart: []string{"bookkeeping import", "web shop customers", "web shop order buyer"}},
		// A purchase order names its supplier by name only, so it cannot
		// tell two suppliers of one name apart: it takes the one here.
		{kind: mbimport.PartySupplier, sources: []string{"bookkeeping import", "document reading", "purchase order"},
			same: harbourPaper, alike: [2]matrixParty{harbourPaper, harbourPaperOther},
			apart: []string{"bookkeeping import", "document reading"}},
	}
	for _, c := range cases {
		for _, a := range c.sources {
			for _, b := range c.sources {
				t.Run(c.kind+": "+a+" then "+b, func(t *testing.T) {
					t.Parallel()
					e := newPartyMatrixEnv(t, c.kind)
					e.deliver(a, c.same)
					e.deliver(b, c.same)
					ids := e.partyIDs()
					if c.kind == mbimport.PartySupplier && a == "purchase order" && b == "document reading" {
						// The order gave a name only; a reading with a VAT
						// number is never linked on a name alone. With
						// nothing else to compare, the same name proposes
						// the two on the duplicates list (#120): the shop
						// merges, never the reading.
						require.Len(t, ids, 2, "a name alone never links")
						pairs, err := appparties.NewService(appparties.Deps{DB: e.shop.db, Store: repositories.NewPartyRepo(e.shop.db)}).
							Duplicates(e.shop.ctx, parties.Supplier)
						require.NoError(t, err)
						require.Len(t, pairs, 1, "the two are proposed")
						assert.Equal(t, []parties.Reason{parties.ByName}, pairs[0].Reasons)
						assert.False(t, pairs[0].Strong)
						assert.True(t, e.keyed(a, c.same, pairs[0].Keep.ID), "the order's supplier, stored first, is the one kept")
						assert.True(t, e.keyed(b, c.same, pairs[0].Drop.ID))
						return
					}
					require.Len(t, ids, 1, "one party for the one real-world party")
					assert.True(t, e.keyed(a, c.same, ids[0]), "%s points at it", a)
					assert.True(t, e.keyed(b, c.same, ids[0]), "%s points at it", b)
				})
			}
		}
		for _, a := range c.apart {
			for _, b := range c.apart {
				t.Run(c.kind+": look-alikes: "+a+" then "+b, func(t *testing.T) {
					t.Parallel()
					e := newPartyMatrixEnv(t, c.kind)
					e.decide = mbimport.DecideCreate
					e.deliver(a, c.alike[0])
					e.deliver(b, c.alike[1])
					assert.Len(t, e.partyIDs(), 2, "two parties that share a name stay two")
				})
			}
		}
	}
}

// readDocument is a draft whose file was read, naming p as its sender.
func (e *partyMatrixEnv) readDocument(p matrixParty) string {
	t := e.t
	var docID string
	require.NoError(t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
		repo := repositories.NewIncomingDocumentRepo(e.shop.db)
		d, err := incoming.New(tenant.IDFromContext(ctx), incoming.PurchaseInvoice, "EUR", time.Now())
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, d))
		docID = d.ID
		rec := incoming.NewRecognition(*d, time.Now())
		rec.Status = incoming.ReadDone
		rec.Supplier = incoming.ReadSupplier{Name: p.company, VATNumber: p.vat, Email: p.email, Zipcode: "1011 AB", Country: "NL"}
		return repo.SaveRecognition(ctx, rec)
	}))
	return docID
}

// A supplier typed on a purchase order by name, then a document read
// naming it with a VAT number: making a supplier of the reading would make
// a second one, so the order's supplier is suggested (never linked by
// itself), and using it makes none.
func TestDedupeMatrix_ReadSupplierSuggestedByName(t *testing.T) {
	t.Parallel()
	e := newPartyMatrixEnv(t, mbimport.PartySupplier)
	e.deliver("purchase order", harbourPaper)
	poSupplier := e.partyIDs()
	require.Len(t, poSupplier, 1)

	docID := e.readDocument(harbourPaper)
	got, err := e.incoming.SupplierSuggestions(e.shop.ctx, docID)
	require.NoError(t, err)
	require.Len(t, got, 1, "the order's supplier is suggested")
	assert.Equal(t, poSupplier[0], got[0].ID)
	assert.Len(t, e.partyIDs(), 1, "nothing made before the user chooses")

	_, err = e.incoming.SupplierFromReading(e.shop.ctx, docID, "not-suggested")
	assert.ErrorIs(t, err, incoming.ErrSupplierNotSuggested)

	d, err := e.incoming.SupplierFromReading(e.shop.ctx, docID, got[0].ID)
	require.NoError(t, err)
	require.NotNil(t, d.SupplierID)
	assert.Equal(t, poSupplier[0], *d.SupplierID)
	assert.Equal(t, poSupplier, e.partyIDs(), "no second supplier")
}
