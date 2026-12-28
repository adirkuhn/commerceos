//go:build integration

package repositories_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	mbhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/mbimport"
	statementshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	"github.com/adirkuhn/commerceos/infrastructure/mbimporttargets"
	"github.com/adirkuhn/commerceos/infrastructure/moneybirdapi"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// standInMoneybird answers the importer's requests for one administration
// ("100") with placeholder records.
// mutations, when given, are the bank transactions instead of the one.
func standInMoneybird(t *testing.T, mutations ...string) *httptest.Server {
	var o standInBooksOptions
	if len(mutations) > 0 {
		o.Synced = map[string][]string{"financial_mutations": mutations}
	}
	return standInBooks(t, o)
}

// standInBooksOptions replace the stand-in books' records: Synced by kind
// ("contacts", "sales_invoices", "documents/purchase_invoices",
// "documents/receipts", "external_sales_invoices", "financial_mutations";
// nil or empty slice leaves none), Lists and Files by request path.
type standInBooksOptions struct {
	Synced map[string][]string
	Lists  map[string]string
	Files  map[string]string
}

// standInBooks is the stand-in books with records replaced (see
// standInBooksOptions).
func standInBooks(t *testing.T, o standInBooksOptions) *httptest.Server {
	lists := map[string]string{
		"/administrations.json": `[{"id": 100, "name": "Example Shop B.V.", "country": "NL", "currency": "EUR"}]`,
		"/100/ledger_accounts.json": `[{"id": 1, "name": "Omzet diensten", "account_type": "revenue", "account_id": "8100"},
			{"id": 2, "name": "Advertenties", "account_type": "expenses", "account_id": "4710"},
			{"id": 3, "name": "Computers", "account_type": "non_current_assets", "account_id": "0110"}]`,
		"/100/tax_rates.json": `[{"id": 21, "name": "21%", "percentage": "21.0", "tax_rate_type": "sales_invoice"},
			{"id": 22, "name": "21% in", "percentage": "21.0", "tax_rate_type": "purchase_invoice"}]`,
		"/100/financial_accounts.json": `[{"id": 50, "type": "FinancialAccount::BankAccount", "name": "Zakelijk", "identifier": "NL91ABNA0417164300", "currency": "EUR"}]`,
		"/100/assets.json":             `[{"id": 70, "name": "Laptop", "ledger_account_id": 3, "purchase_date": "2026-01-15", "purchase_value": "1200.0", "value_change_plan": {"active": true, "lifespan_in_years": "3.0", "residual_value": "0.0"}}]`,
		"/100/contacts/30.json":        `{"id": 30, "company_name": "Example Shop B.V.", "tax_number": "NL123456782B01", "address1": "Voorbeeldstraat 1", "zipcode": "1234 AB", "city": "Amsterdam", "country": "NL"}`,
		"/100/contacts/31.json":        `{"id": 31, "company_name": "Beispiel GmbH", "email": "info@example.com", "country": "DE"}`,
	}
	synced := map[string][]string{
		"sales_invoices": {`{"id": 10, "contact_id": 30, "invoice_id": "MB-0001", "state": "open", "invoice_date": "2026-02-01", "due_date": "2026-02-15", "currency": "EUR",
			"details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "2.0", "description": "Carne Seca", "price": "12.5"}],
			"payments": [{"id": 1, "payment_date": "2026-02-10", "price": "10.0"}]}`},
		"documents/purchase_invoices": {`{"id": 40, "contact_id": 31, "reference": "INV-9", "date": "2026-02-03", "due_date": "2026-03-03", "state": "open", "currency": "EUR",
			"details": [{"ledger_account_id": 2, "tax_rate_id": 22, "amount_decimal": "1", "description": "Ads", "price": "100"}],
			"attachments": [{"id": 90, "filename": "inv-9.pdf", "content_type": "application/pdf"}]}`},
		"documents/receipts":  {},
		"contacts":            {`{"id": 32, "firstname": "Jan", "lastname": "Voorbeeld", "email": "jan@example.com"}`},
		"financial_mutations": {`{"id": 60, "financial_account_id": 50, "date": "2026-02-10", "amount": "10.0", "message": "MB-0001", "contra_account_name": "Example Shop B.V."}`},
	}
	files := map[string]string{
		"/100/sales_invoices/10/download_pdf":                         "%PDF-1.4 invoice",
		"/100/documents/purchase_invoices/40/attachments/90/download": "%PDF-1.4 purchase",
	}
	for k, v := range o.Synced {
		synced[k] = v
	}
	for k, v := range o.Lists {
		lists[k] = v
	}
	for k, v := range o.Files {
		files[k] = v
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/api/v2")
		if body, ok := files[p]; ok {
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = io.WriteString(w, body)
			return
		}
		if kind, ok := strings.CutSuffix(strings.TrimPrefix(p, "/100/"), "/synchronization.json"); ok {
			records := synced[kind]
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				var ids []map[string]any
				for _, s := range records {
					var v map[string]any
					_ = json.Unmarshal([]byte(s), &v)
					ids = append(ids, map[string]any{"id": v["id"], "version": 1})
				}
				_ = json.NewEncoder(w).Encode(ids)
				return
			}
			_, _ = io.WriteString(w, "["+strings.Join(records, ",")+"]")
			return
		}
		if body, ok := lists[p]; ok {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
}

// importShop is a shop with a chart, VAT codes and fixed asset accounts,
// and an importer reading the stand-in Moneybird.
func importShop(t *testing.T, srv *httptest.Server, now time.Time) (context.Context, *appmb.Service, *eventrecordtest.Outbox, func(string, ...any) int, func(string, ...any) string) {
	s := newImportShop(t, srv, now)
	return s.ctx, s.svc, s.outbox, s.count, s.value
}

// importTestShop is importShop with its database and tenant.
type importTestShop struct {
	ctx    context.Context
	db     *gorm.DB
	tid    string
	svc    *appmb.Service
	outbox *eventrecordtest.Outbox
	count  func(string, ...any) int
	value  func(string, ...any) string
}

func newImportShop(t *testing.T, srv *httptest.Server, now time.Time) importTestShop {
	gdb := newIntegrationDB(t)
	tid, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)

	ledgerRepo, setups := repositories.NewLedgerRepo(gdb), repositories.NewLedgerSetupRepo(gdb)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repositories.NewTenantSettingsRepo(gdb).Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid,
			DefaultCurrency: "EUR", Language: "en", DefaultTaxCountry: "NL"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: now}))
		return repositories.NewVATCodeRepo(gdb).CreateAll(ctx, []vat.Code{
			{TenantID: tid, Key: "sales_high", Name: "High", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true, IsDefault: true},
			{TenantID: tid, Key: "purchase_high", Name: "Input", Kind: vat.Purchase, RateBasisPoints: 2100, Boxes: []string{"5b"}, Active: true},
		})
	}))
	outbox := &eventrecordtest.Outbox{}
	_, err := statementshandler.NewAssetService(gdb, outbox).SetUpAccounts(ctx, nil)
	require.NoError(t, err)

	svc := appmb.NewService(appmb.Deps{DB: gdb, Store: repositories.NewMoneybirdImportRepo(gdb),
		Source: moneybirdapi.Source{BaseURL: srv.URL + "/api/v2"}, Sealer: mbhandler.Sealer{Secret: "integration-secret"},
		Targets: mbimporttargets.New(gdb, outbox, storage.NewLocalStorage(t.TempDir(), "http://files.example.com")),
		Sales:   mbimporttargets.NewSales(gdb, outbox), Outbox: outbox,
		Now: func() time.Time { return now }})
	count := func(q string, args ...any) int {
		var n int
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			return tx(ctx).Raw(q, args...).Scan(&n).Error
		}))
		return n
	}
	value := func(q string, args ...any) string {
		var v string
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			return tx(ctx).Raw(q, args...).Scan(&v).Error
		}))
		return v
	}
	return importTestShop{ctx: ctx, db: gdb, tid: tid, svc: svc, outbox: outbox, count: count, value: value}
}

func TestMoneybirdImport_TakesAnAdministrationInThroughTheShop(t *testing.T) {
	t.Parallel()
	srv := standInMoneybird(t)
	defer srv.Close()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	ctx, svc, outbox, count, _ := importShop(t, srv, now)

	_, err := svc.Start(ctx, "wrong", "100")
	assert.ErrorIs(t, err, mbimport.ErrTokenRejected)
	j, err := svc.Start(ctx, "good-token", "100")
	require.NoError(t, err)
	assert.Equal(t, "Example Shop B.V.", j.AdministrationName)
	_, err = svc.Start(ctx, "good-token", "100")
	assert.ErrorIs(t, err, mbimport.ErrRunning)

	require.NoError(t, svc.RunDue(context.Background()))

	st, err := svc.Status(ctx)
	require.NoError(t, err)
	require.Equal(t, mbimport.Done, st.Job.State, "%s %+v", st.Job.LastError, st.Problems)
	assert.Empty(t, st.Problems)
	assert.Nil(t, st.Job.SealedToken, "the token is forgotten")

	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices WHERE number = 'MB-0001' AND file_url IS NOT NULL`), "kept with its number and PDF")
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoice_payments`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM incoming_documents WHERE reference = 'INV-9' AND status = 'booked'`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM incoming_document_attachments`))
	assert.Equal(t, 2, count(`SELECT count(*) FROM customers`), "the invoiced contact and the one no document named")
	assert.Equal(t, 1, count(`SELECT count(*) FROM suppliers WHERE name = 'Beispiel GmbH'`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM bank_transactions`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM fixed_assets WHERE life_months = 36 AND cost_minor = 120000`))
	assert.Equal(t, 3, count(`SELECT count(*) FROM ledger_accounts WHERE code IN ('8100', '4710', '0110')`), "the categories the chart lacked")
	assert.Equal(t, 1, count(`SELECT count(*) FROM moneybird_imports WHERE token_encrypted IS NULL`))
	assert.Contains(t, outbox.Subjects(), "integrations.moneybird_import.finished")
	assert.Contains(t, outbox.Subjects(), "invoices.external_invoice.recorded", "through the shop's own use case")

	// Run again: everything is here already.
	_, err = svc.Start(ctx, "good-token", "100")
	require.NoError(t, err)
	require.NoError(t, svc.RunDue(context.Background()))
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM incoming_documents`))
	assert.Equal(t, 2, count(`SELECT count(*) FROM customers`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM bank_transactions`))
}

func TestMoneybirdImport_MergesContactsAndHoldsSameNames(t *testing.T) {
	t.Parallel()
	srv := standInMoneybird(t)
	defer srv.Close()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	ctx, svc, outbox, count, exec := importShop(t, srv, now)

	// Here already: the invoiced contact by its VAT number, written
	// otherwise and with no address; a supplier with only the same name.
	customerID := exec(`INSERT INTO customers (tenant_id, customer_type, company_name, vat_number, email, client_number)
		VALUES (current_setting('app.current_tenant')::uuid, 'company', 'Example Shop', 'nl 1234.56782.b01', 'orders@example.com', 'K-1') RETURNING id`)
	supplierID := exec(`INSERT INTO suppliers (tenant_id, name, status) VALUES (current_setting('app.current_tenant')::uuid, 'Beispiel', 'active') RETURNING id`)

	_, err := svc.Start(ctx, "good-token", "100")
	require.NoError(t, err)
	require.NoError(t, svc.RunDue(context.Background()))

	assert.Equal(t, 2, count(`SELECT count(*) FROM customers`), "merged, plus the contact no document named")
	assert.Equal(t, 1, count(`SELECT count(*) FROM customers WHERE id = ? AND company_name = 'Example Shop'
		AND email = 'orders@example.com' AND billing_address_1 = 'Voorbeeldstraat 1' AND billing_city = 'Amsterdam'`, customerID),
		"empty fields filled, filled ones kept")
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices WHERE customer_id = ?`, customerID))
	assert.Equal(t, 1, count(`SELECT count(*) FROM suppliers`), "the same name is held, not added")
	assert.Equal(t, 0, count(`SELECT count(*) FROM incoming_documents`), "its document waits")

	st, err := svc.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, mbimport.Summary{Merged: 1, Created: 1, ToReview: 1}, st.Summary)
	require.Len(t, st.Reviews, 1)
	assert.Equal(t, supplierID, st.Reviews[0].CandidateID)
	assert.Equal(t, "Beispiel GmbH", st.Reviews[0].Party.CompanyName)
	assert.Equal(t, "Beispiel", st.Candidates[appmb.CandidateKey("supplier", supplierID)].Name)

	_, err = svc.Decide(ctx, mbimport.PartySupplier, "31", mbimport.DecideMerge)
	require.NoError(t, err)
	assert.Equal(t, 1, count(`SELECT count(*) FROM suppliers WHERE id = ? AND name = 'Beispiel' AND email = 'info@example.com'`, supplierID))
	assert.Equal(t, 0, count(`SELECT count(*) FROM moneybird_import_reviews WHERE contact <> '{}'::jsonb`), "a decided contact's details are dropped")
	assert.Contains(t, outbox.Subjects(), "integrations.moneybird_import.contact_decided")

	_, err = svc.Start(ctx, "good-token", "100")
	require.NoError(t, err)
	require.NoError(t, svc.RunDue(context.Background()))
	assert.Equal(t, 1, count(`SELECT count(*) FROM incoming_documents WHERE supplier_id = ?`, supplierID), "the waiting document came in")
	st, err = svc.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, mbimport.Summary{Merged: 2, Created: 1, ToReview: 0}, st.Summary)
}

// #301: a sales invoice comes in with the amounts Moneybird charged, not
// quantity x its price rounded to the cent (4 x 1.36 = 5.44): 4 x 1.3625
// incl. 21% is 5.45, VAT 0.95 on the rate's total, and the payment of
// 5.45 pays it without a cent open or paid too much. One whose lines still
// don't come to its total comes in, listed as a problem.
func TestMoneybirdImport_KeepsTheAmountsMoneybirdCharged(t *testing.T) {
	t.Parallel()
	srv := standInBooks(t, standInBooksOptions{Synced: map[string][]string{
		"sales_invoices": {
			`{"id": 10, "contact_id": 30, "invoice_id": "MB-0001", "state": "paid", "invoice_date": "2026-02-01", "currency": "EUR", "prices_are_incl_tax": true,
			  "total_price_excl_tax": "4.5", "total_price_incl_tax": "5.45",
			  "details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "4.0", "description": "Coffee", "price": "1.3625",
			               "total_price_excl_tax_with_discount": "4.504132231404958677685950413"}],
			  "tax_totals": [{"tax_rate_id": 21, "taxable_amount": "4.5", "tax_amount": "0.95"}],
			  "payments": [{"id": 1, "payment_date": "2026-02-10", "price": "5.45"}]}`,
			`{"id": 11, "contact_id": 30, "invoice_id": "MB-0002", "state": "open", "invoice_date": "2026-02-02", "currency": "EUR",
			  "total_price_incl_tax": "20.0",
			  "details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "1", "description": "Service", "price": "10"}],
			  "tax_totals": [{"tax_rate_id": 21, "taxable_amount": "10", "tax_amount": "2.1"}]}`,
		},
		"financial_mutations": {},
	}})
	defer srv.Close()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s := newImportShop(t, srv, now)

	_, err := s.svc.Start(s.ctx, "good-token", "100")
	require.NoError(t, err)
	require.NoError(t, s.svc.RunDue(context.Background()))
	st, err := s.svc.Status(s.ctx)
	require.NoError(t, err)
	require.Equal(t, mbimport.Done, st.Job.State, "%s %+v", st.Job.LastError, st.Problems)
	require.Len(t, st.Problems, 1)
	assert.Equal(t, mbimport.ID("11"), st.Problems[0].SourceID)
	assert.Equal(t, "the lines come to 12.10, Moneybird's total is 20.00; check the invoice", st.Problems[0].Message)
	assert.False(t, st.Problems[0].Note)

	id := s.value(`SELECT id FROM invoices WHERE number = 'MB-0001'`)
	var inv *invoices.Invoice
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		inv, err = repositories.NewInvoiceRepo(s.db).Get(ctx, id)
		return err
	}))
	totals := inv.Totals()
	assert.Equal(t, int64(545), totals.Gross)
	assert.Equal(t, int64(450), totals.Net)
	assert.Equal(t, int64(95), totals.VAT)
	assert.Equal(t, "1.36", invoices.DecimalE4(inv.Lines[0].UnitPriceE4(inv.PricesIncludeTax)), "the unit price shown to the cent (#338); the totals stay as charged")
	settled := inv.Settlement(now)
	assert.Equal(t, invoices.StatePaid, settled.State)
	assert.Zero(t, settled.Balance)
	assert.Equal(t, 1, s.count(`SELECT count(*) FROM invoices WHERE number = 'MB-0002'`), "imported all the same")
}
