//go:build integration

package repositories_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	mbhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/mbimport"
	"github.com/adirkuhn/commerceos/infrastructure/mbimporttargets"
	"github.com/adirkuhn/commerceos/infrastructure/moneybirdapi"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// dutchStandIn is a Dutch shop's administration with placeholder data: the
// rates such shops have (home rates, reverse charge, ICP, export, OSS,
// purchase rates and an old 6% rate), 50 contacts, 320 invoices sharing
// them with the contact written in as Moneybird does, and purchases. It
// counts the requests by path.
type dutchStandIn struct {
	*httptest.Server
	mu    sync.Mutex
	calls map[string]int
}

func (s *dutchStandIn) count(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls[key]++
}

func (s *dutchStandIn) callsTo(prefix string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, v := range s.calls {
		if strings.HasPrefix(k, prefix) {
			n += v
		}
	}
	return n
}

func (s *dutchStandIn) contactCalls() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for k, v := range s.calls {
		if strings.Contains(k, "contacts") {
			out[k] = v
		}
	}
	return out
}

func newDutchStandIn(t *testing.T) *dutchStandIn {
	const contacts, invoices = 50, 320
	var contactFields func(int) string
	// Moneybird's contacts were made long before the import.
	contact := func(i int) string {
		return strings.Replace(contactFields(i), "{", fmt.Sprintf(`{"created_at": "2019-04-%02dT09:30:00.000Z", `, 1+i%28), 1)
	}
	contactFields = func(i int) string {
		switch {
		case i == 0:
			return fmt.Sprintf(`{"id": %d, "firstname": "Jan", "lastname": "Voorbeeld"}`, 1000+i)
		case i%3 == 0:
			return fmt.Sprintf(`{"id": %d, "firstname": "Klant", "lastname": "Voorbeeld %d", "email": "klant%d@example.com", "country": "NL"}`, 1000+i, i, i)
		}
		return fmt.Sprintf(`{"id": %d, "company_name": "Voorbeeld %d B.V.", "tax_number": "NL%09dB01", "email": "info%d@example.com", "phone": "+31 20 123 %04d", "country": "NL"}`,
			1000+i, i, 100000000+i, i, i)
	}
	rates := `[{"id": 201, "name": "21% btw", "percentage": "21.0", "tax_rate_type": "sales_invoice"},
		{"id": 202, "name": "9% btw", "percentage": "9.0", "tax_rate_type": "sales_invoice"},
		{"id": 203, "name": "0% btw", "percentage": "0.0", "tax_rate_type": "sales_invoice"},
		{"id": 204, "name": "Btw verlegd", "percentage": "0.0", "tax_rate_type": "sales_invoice"},
		{"id": 205, "name": "Intracommunautaire levering", "percentage": "0.0", "tax_rate_type": "sales_invoice"},
		{"id": 206, "name": "Export buiten de EU", "percentage": "0.0", "tax_rate_type": "sales_invoice"},
		{"id": 208, "name": "21% BTW België", "percentage": "21.0", "tax_rate_type": "sales_invoice", "country": "BE"},
		{"id": 211, "name": "21% btw", "percentage": "21.0", "tax_rate_type": "purchase_invoice"},
		{"id": 212, "name": "9% btw", "percentage": "9.0", "tax_rate_type": "purchase_invoice"},
		{"id": 214, "name": "21% btw verlegd", "percentage": "21.0", "tax_rate_type": "purchase_invoice"},
		{"id": 215, "name": "21% btw binnen de EU", "percentage": "21.0", "tax_rate_type": "purchase_invoice"},
		{"id": 217, "name": "6% btw", "percentage": "6.0", "tax_rate_type": "sales_invoice"}]`
	salesRates := []int{201, 202, 203, 204, 205, 206, 208, 217}
	var sales, purchases, cs []string
	for i := 0; i < contacts; i++ {
		cs = append(cs, contact(i))
	}
	for i := 0; i < invoices; i++ {
		c := i % contacts
		// Every 40th is a 0.00 invoice Moneybird marks paid with a 0.00 payment.
		price, payments := "10.0", "[]"
		if i%40 == 39 {
			price, payments = "0.0", fmt.Sprintf(`[{"id": %d, "payment_date": "2026-02-01", "price": "0.0"}]`, 9000+i)
		}
		// The second invoices a webshop order that is in the shop too.
		reference := ""
		if i == 1 {
			reference = `"reference": "Order #1234", `
		}
		sales = append(sales, fmt.Sprintf(`{"id": %d, "contact_id": %d, "contact": %s, "invoice_id": "2026-%04d", "state": "open", "invoice_date": "2026-02-01", "due_date": "2026-03-01", "currency": "EUR", %s
			"details": [{"ledger_account_id": 1, "tax_rate_id": %d, "amount_decimal": "1.0", "description": "Carne Seca", "price": "%s"}], "payments": %s}`,
			5000+i, 1000+c, contact(c), i+1, reference, salesRates[i%len(salesRates)], price, payments))
	}
	// A till's sales, booked in Moneybird as invoiced elsewhere: prices with
	// VAT, paid at once. The first's order is in the shop, the second's is
	// invoiced here already; the third has prices without VAT, the fourth is
	// in dollars, the fifth not finished in Moneybird, the sixth has a file.
	var tillSales []string
	for i := 0; i < 60; i++ {
		c := i % contacts
		state, incl, money, files := "paid", "true", `"currency": "EUR",`, "[]"
		pay := `{"id": %d, "payment_date": "2026-07-01", "price": "12.1"}`
		switch i {
		case 2:
			incl = "false"
		case 3:
			incl, money = "false", `"currency": "USD", "total_price_incl_tax": "14.64", "total_price_incl_tax_base": "13.47",`
			pay = `{"id": %d, "payment_date": "2026-07-01", "price": "14.64", "price_base": "13.31"}`
		case 4:
			state = "new"
		case 5:
			files = `[{"id": 7200, "filename": "bon.pdf", "content_type": "application/pdf"}]`
		}
		tillSales = append(tillSales, fmt.Sprintf(`{"id": %d, "contact_id": %d, "reference": "POS-17000000%05d", "date": "2026-07-01", "due_date": "2026-07-01",
			"state": "%s", "prices_are_incl_tax": %s, `+money+`
			"details": [{"ledger_account_id": 1, "tax_rate_id": 201, "amount_decimal": "1", "description": "Carne Seca", "price": "12.1"}],
			"payments": [`+pay+`], "attachments": %s}`, 6000+i, 1000+c, i, state, incl, 9500+i, files))
	}
	purchaseRates := []int{211, 212, 214, 215}
	for i := 0; i < 8; i++ {
		c := (i % 4) + 1
		// The last is in dollars and paid: Moneybird booked 60.50 USD as
		// 55.66 EUR, and the payment of 60.50 USD as 55.00 EUR.
		money := `"currency": "EUR",`
		if i == 7 {
			money = `"currency": "USD", "total_price_incl_tax": "60.5", "total_price_incl_tax_base": "55.66",
				"payments": [{"id": 9901, "payment_date": "2026-02-20", "price": "60.5", "price_base": "55.0"}],`
		}
		purchases = append(purchases, fmt.Sprintf(`{"id": %d, "contact_id": %d, "reference": "IN-%d", "date": "2026-02-03", "due_date": "2026-03-03", "state": "open", `+money+`
			"details": [{"ledger_account_id": 2, "tax_rate_id": %d, "amount_decimal": "1", "description": "Inkoop", "price": "50"}],
			"attachments": [{"id": %d, "filename": "factuur.pdf", "content_type": "application/pdf"}, {"id": %d, "filename": "bericht.eml", "content_type": "message/rfc822"}]}`,
			8000+i, 1000+c, i, purchaseRates[i%len(purchaseRates)], 7000+i, 7100+i))
	}
	lists := map[string]string{
		"/administrations.json": `[{"id": 100, "name": "Example Shop B.V.", "country": "NL", "currency": "EUR"}]`,
		"/100/ledger_accounts.json": `[{"id": 1, "name": "Omzet", "account_type": "revenue", "account_id": "8000", "taxonomy_item": {"code": "WOmzNohOlh"}},
			{"id": 2, "name": "Inkoopkosten", "account_type": "direct_costs", "account_id": "7000"},
			{"id": 3, "name": "Debiteuren", "account_type": "current_assets", "account_id": "1300", "taxonomy_item": {"code": "BVorDebHad"}},
			{"id": 4, "name": "Crediteuren", "account_type": "current_liabilities", "account_id": "1600", "taxonomy_item": {"code": "BSchCreHac"}},
			{"id": 5, "name": "Inventaris", "account_type": "non_current_assets", "account_id": "0100"}]`,
		"/100/tax_rates.json":          rates,
		"/100/financial_accounts.json": `[]`,
		"/100/assets.json": `[{"id": 70, "name": "Laptop", "ledger_account_id": 5, "purchase_date": "2026-01-15", "purchase_value": "1200.0",
			"value_change_plan": {"active": true, "lifespan_in_years": "3.0", "residual_value": "0.0"}, "disposal": null}]`,
	}
	synced := map[string][]string{
		"sales_invoices": sales, "external_sales_invoices": tillSales, "documents/purchase_invoices": purchases,
		// A receipt not processed in Moneybird yet.
		"documents/receipts": {`{"id": 8100, "contact_id": 1001, "reference": "B-1", "date": "2026-10-05", "state": "new", "currency": "EUR",
			"details": [{"ledger_account_id": 2, "tax_rate_id": 211, "amount_decimal": "1", "description": "Inkoop", "price": "5"}], "attachments": []}`},
		"contacts": cs, "financial_mutations": {},
	}
	s := &dutchStandIn{calls: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/api/v2")
		s.count(r.Method + " " + p)
		// A purchase's attachments: its PDF, and the mail it came in by
		// (Moneybird keeps it as .eml), carrying the same PDF.
		if strings.Contains(p, "/attachments/") {
			if strings.Contains(p, "/attachments/71") {
				_, _ = io.WriteString(w, "From: Jan Voorbeeld <jan@example.com>\r\nSubject: Factuur\r\nMIME-Version: 1.0\r\n"+
					"Content-Type: multipart/mixed; boundary=XX\r\n\r\n--XX\r\nContent-Type: text/plain\r\n\r\nZie bijlage.\r\n"+
					"--XX\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"factuur.pdf\"\r\n\r\n%PDF-1.4 purchase\r\n--XX--\r\n")
				return
			}
			_, _ = io.WriteString(w, "%PDF-1.4 purchase")
			return
		}
		if strings.HasSuffix(p, "/download_pdf") {
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = io.WriteString(w, "%PDF-1.4 invoice")
			return
		}
		if kind, ok := strings.CutSuffix(strings.TrimPrefix(p, "/100/"), "/synchronization.json"); ok {
			records := synced[kind]
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				var ids []map[string]any
				for _, rec := range records {
					var v map[string]any
					_ = json.Unmarshal([]byte(rec), &v)
					ids = append(ids, map[string]any{"id": v["id"], "version": 1})
				}
				_ = json.NewEncoder(w).Encode(ids)
				return
			}
			var body struct {
				IDs []string `json:"ids"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			want := map[string]bool{}
			for _, id := range body.IDs {
				want[id] = true
			}
			var out []string
			for _, rec := range records {
				var v struct {
					ID json.Number `json:"id"`
				}
				_ = json.Unmarshal([]byte(rec), &v)
				if len(want) == 0 || want[v.ID.String()] {
					out = append(out, rec)
				}
			}
			_, _ = io.WriteString(w, "["+strings.Join(out, ",")+"]")
			return
		}
		if body, ok := lists[p]; ok {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(s.Close)
	return s
}

// TestMoneybirdImport_ADutchShopWithNoChartYet: the chart comes from
// Moneybird, every common rate maps to its code without a warning, the old
// 6% rate gets a code, contacts need no request of their own, and the
// invoices' PDFs come in last.
func TestMoneybirdImport_ADutchShopWithNoChartYet(t *testing.T) {
	t.Parallel()
	srv := newDutchStandIn(t)
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	gdb := newIntegrationDB(t)
	tid, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repositories.NewTenantSettingsRepo(gdb).Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid,
			DefaultCurrency: "EUR", Language: "nl", DefaultTaxCountry: "NL"}))
		codes := vat.SeedFor("NL", "nl")
		for i := range codes {
			codes[i].TenantID = tid
		}
		if err := repositories.NewVATCodeRepo(gdb).CreateAll(ctx, codes); err != nil {
			return err
		}
		return nil
	}))
	// Orders in the shop already: the till's first sale's, and the second's
	// with its invoice made here; a webshop order a Moneybird invoice names.
	var tillOrder, invoicedOrder, webOrder, ownInvoice string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		order := func(source, ext, number string) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code,
				occurred_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'EUR', now(), now(), now()) RETURNING id`,
				tid, source, ext, number, warehouseID).Scan(&id).Error)
			return id
		}
		tillOrder = order("pos", "POS-1700000000000", "POS-1700000000000")
		invoicedOrder = order("pos", "POS-1700000000001", "POS-1700000000001")
		webOrder = order("woocommerce", "991", "1234")
		return tx(ctx).Raw(`INSERT INTO invoices (tenant_id, status, currency, language, sales_order_id) VALUES (?, 'draft', 'EUR', 'nl', ?) RETURNING id`,
			tid, invoicedOrder).Scan(&ownInvoice).Error
	}))
	outbox := &eventrecordtest.Outbox{}
	svc := appmb.NewService(appmb.Deps{DB: gdb, Store: repositories.NewMoneybirdImportRepo(gdb),
		// No rate limit of Moneybird's to keep: the stand-in has none.
		Source: moneybirdapi.Source{BaseURL: srv.URL + "/api/v2", Limit: 1_000_000, Window: time.Minute}, Sealer: mbhandler.Sealer{Secret: "integration-secret"},
		Targets: mbimporttargets.New(gdb, outbox, storage.NewLocalStorage(t.TempDir(), "http://files.example.com")), Outbox: outbox,
		Now: func() time.Time { return now }})
	count := func(q string, args ...any) int {
		var n int
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			return tx(ctx).Raw(q, args...).Scan(&n).Error
		}))
		return n
	}

	setup, err := svc.Setup(ctx)
	require.NoError(t, err)
	assert.True(t, setup.ChartFromMoneybird)
	assert.False(t, setup.TokenSaved)

	_, err = svc.Start(ctx, "good-token", "100")
	require.NoError(t, err)
	setup, err = svc.Setup(ctx)
	require.NoError(t, err)
	assert.True(t, setup.TokenSaved, "a token Moneybird accepted is saved")
	assert.Equal(t, 1, count(`SELECT count(*) FROM moneybird_import_settings WHERE token_encrypted NOT LIKE '%good-token%'`), "encrypted")

	for i := 0; i < 5; i++ {
		require.NoError(t, svc.RunDue(context.Background()))
	}
	st, err := svc.Status(ctx)
	require.NoError(t, err)
	require.Equal(t, mbimport.Done, st.Job.State, "%s %+v", st.Job.LastError, st.Problems)

	assert.Zero(t, st.ProblemCount, "a clean import: %+v", st.Problems)
	var notes []string
	for _, p := range st.Problems {
		assert.True(t, p.Note, p.Message)
		notes = append(notes, p.Message)
	}
	assert.ElementsMatch(t, []string{`created VAT code 6% "6% btw", sales`,
		`order "POS-1700000000001" is invoiced here already; linked to that invoice, not booked again`,
		`not finished in Moneybird (new), so not in its books: left out`,
		`not processed in Moneybird yet, so not in its books: it came in unbooked; check it and book it here`,
	}, notes, "no rate is unclear; every sale and purchase left out or linked is told")
	assert.Zero(t, count(`SELECT count(*) FROM invoice_payments p JOIN invoices i ON i.id = p.invoice_id WHERE i.number LIKE '2026-%'`),
		"a 0.00 payment is no payment")

	// The till's sales: each an invoice recorded from elsewhere, numbered
	// by its reference, paid, at 21% included.
	assert.Equal(t, 58, count(`SELECT count(*) FROM invoices WHERE external AND number LIKE 'POS-%'`), "less the one invoiced here and the unfinished one")
	assert.Equal(t, 58, count(`SELECT count(*) FROM invoice_payments p JOIN invoices i ON i.id = p.invoice_id WHERE i.number LIKE 'POS-%'`))
	assert.Equal(t, 58, count(`SELECT count(*) FROM invoice_lines l JOIN invoices i ON i.id = l.invoice_id JOIN vat_codes c ON c.id = l.vat_code_id
		WHERE i.number LIKE 'POS-%' AND c.key = 'sales_high'`))
	assert.Equal(t, 56, count(`SELECT count(*) FROM invoices WHERE number LIKE 'POS-%' AND prices_include_tax`))
	recorded := 0
	for _, e := range outbox.Events {
		if e.Subject == "invoices.external_invoice.recorded" {
			recorded++
		}
	}
	assert.Equal(t, 320+58, recorded, "each raised for the journal to book, so it is in the VAT return")
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices WHERE number = 'POS-1700000000003' AND currency = 'USD' AND fx_rate_micros = 1086860`),
		"at Moneybird's rate")
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices WHERE number = 'POS-1700000000000' AND sales_order_id = ?`, tillOrder),
		"the order's invoice")
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices WHERE sales_order_id = ?`, invoicedOrder), "invoiced once")
	assert.Equal(t, 1, count(`SELECT count(*) FROM moneybird_import_links WHERE kind = 'external_sales_invoice' AND source_id = '6001' AND target_id = ?`, ownInvoice),
		"linked to the invoice made here")
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices WHERE number = '2026-0002' AND sales_order_id = ?`, webOrder),
		"a Moneybird invoice naming a webshop order is that order's")
	assert.Equal(t, 1, count(`SELECT count(*) FROM invoices WHERE number = 'POS-1700000000005' AND file_url IS NOT NULL`), "its file is its original")
	assert.Equal(t, 1, count(`SELECT count(*) FROM incoming_documents WHERE status = 'draft' AND kind = 'receipt'`), "the unprocessed receipt, to book by hand")

	// The chart: the role accounts, Moneybird's debtors and creditors taken
	// as them by their RGS code, its other accounts added.
	assert.Equal(t, 1, count(`SELECT count(*) FROM chart_setups`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM ledger_accounts WHERE role = 'debtors' AND code = '1300'`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM ledger_accounts WHERE code = '1300'`), "not added twice")
	assert.Equal(t, 1, count(`SELECT count(*) FROM ledger_accounts WHERE code = '7000'`))

	// The rates: each maps to the code of its class.
	rates := map[string]string{}
	var links []struct{ SourceID, Key string }
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT l.source_id, c.key FROM moneybird_import_links l JOIN vat_codes c ON c.id::text = l.target_id
			WHERE l.kind = 'tax_rate'`).Scan(&links).Error
	}))
	for _, l := range links {
		rates[l.SourceID] = l.Key
	}
	assert.Equal(t, map[string]string{"201": "sales_high", "202": "sales_low", "203": "sales_zero", "204": "sales_reverse",
		"205": "sales_eu", "206": "sales_export", "208": "oss_be_standard", "211": "purchase_high", "212": "purchase_low",
		"214": "purchase_reverse_high", "215": "purchase_eu_high", "217": ""}, rates, "217 is the 6% code added")
	// The lines carry them as Moneybird had them: an imported invoice keeps
	// its VAT, an OSS rate included.
	for _, k := range []string{"sales_low", "sales_zero", "sales_reverse", "sales_eu", "sales_export", "oss_be_standard"} {
		assert.Equal(t, 40, count(`SELECT count(*) FROM invoice_lines l JOIN vat_codes c ON c.id = l.vat_code_id WHERE c.key = ?`, k), k)
	}
	assert.Equal(t, 40, count(`SELECT count(*) FROM invoice_lines l JOIN vat_codes c ON c.id = l.vat_code_id WHERE c.rate_basis_points = 600`))
	assert.Equal(t, 2, count(`SELECT count(*) FROM incoming_document_lines l JOIN vat_codes c ON c.id = l.vat_code_id WHERE c.key = 'purchase_reverse_high'`))

	assert.Equal(t, 320, count(`SELECT count(*) FROM invoices WHERE file_url IS NOT NULL AND number LIKE '2026-%'`), "every PDF, at the end")
	assert.Equal(t, 50, count(`SELECT count(*) FROM customers`))
	assert.Equal(t, 4, count(`SELECT count(*) FROM suppliers`))
	assert.Equal(t, 50, count(`SELECT count(*) FROM customers WHERE date_created < '2019-05-01' AND date_modified > '2026-01-01'`),
		"each customer keeps the date it was made in Moneybird, so it lists by that")
	assert.Equal(t, 4, count(`SELECT count(*) FROM suppliers WHERE created_at < '2019-05-01'`))
	assert.Equal(t, 8, count(`SELECT count(*) FROM incoming_documents WHERE status = 'booked'`))
	assert.Equal(t, 8, count(`SELECT count(*) FROM incoming_document_attachments`), "each purchase's PDF once, not again from its mail")
	// The asset: a chart made from Moneybird had no fixed asset accounts;
	// they are set up, Moneybird's own asset account holding the cost.
	assert.Equal(t, 1, count(`SELECT count(*) FROM fixed_assets`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM ledger_accounts WHERE code = '0100' AND role = 'fixed_assets'`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM ledger_accounts WHERE role = 'accumulated_depreciation'`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM ledger_accounts WHERE role = 'depreciation'`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM incoming_documents WHERE currency = 'USD' AND fx_rate_micros = 1086957`), "at Moneybird's rate")
	assert.Equal(t, 1, count(`SELECT count(*) FROM incoming_document_payments`))
	assert.Equal(t, 1, count(`SELECT count(*) FROM exchange_rates_daily WHERE currency_code = 'USD' AND rate_date = '2026-02-20' AND rate_micros = 1100000 AND source = 'manual'`),
		"the payment day's rate, so the payment books")
	for path := range srv.contactCalls() {
		assert.Contains(t, path, "/contacts/synchronization.json", "no contact read on its own")
	}
	assert.LessOrEqual(t, srv.callsTo("POST /100/contacts/synchronization"), 2)
	for _, e := range outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "good-token")
		if strings.HasPrefix(e.Subject, "integrations.moneybird_import.") {
			assert.NotContains(t, fmt.Sprint(e.Payload), "Voorbeeld")
		}
	}
}
