//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/parties"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func newPartyCustomer(t *testing.T, ctx context.Context, c customersDomain.Customer) *customersDomain.Customer {
	t.Helper()
	c.TenantID = tenant.IDFromContext(ctx)
	c.DateCreated, c.DateModified = time.Now().UTC(), time.Now().UTC()
	require.NoError(t, repositories.NewCustomerRepo(nil).Create(ctx, &c))
	return &c
}

func newPartySupplier(t *testing.T, ctx context.Context, s suppliersDomain.Supplier) *suppliersDomain.Supplier {
	t.Helper()
	s.TenantID, s.Status = tenant.IDFromContext(ctx), suppliersDomain.SupplierStatusActive
	s.CreatedAt, s.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	require.NoError(t, repositories.NewSupplierRepo(nil).Create(ctx, &s))
	return &s
}

func count(t *testing.T, ctx context.Context, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, tx(ctx).Raw(q, args...).Scan(&n).Error)
	return n
}

func TestPartyRepo_ByKeys_and_All(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewPartyRepo(db)
	woo := int64(41)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a := newPartyCustomer(t, ctx, customersDomain.Customer{CompanyName: "Bakkerij Voorbeeld", Type: customersDomain.TypeCompany,
			VATNumber: "NL 1234.5678.2B01", WooCustomerID: &woo})
		b := newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "Jan", LastName: "Voorbeeld",
			Billing: customersDomain.Address{Email: "Jan@Voorbeeld.nl", Postcode: "1234 AB"}})
		c := newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "Els", KVKNumber: "1234 5678",
			Invoicing: customersDomain.Invoicing{IBAN: "NL91ABNA0417164300"}})
		newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "Other", Email: "other@voorbeeld.nl"})
		require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id)
			VALUES (?, 'adm-1', 'customer', 'c-9', ?)`, tenant.IDFromContext(ctx), b.ID).Error)

		got, err := repo.ByKeys(ctx, parties.Customer, []string{"NL123456782B01"}, []string{"12345678"}, nil, []string{"jan@voorbeeld.nl"})
		require.NoError(t, err)
		byID := map[string]parties.Party{}
		for _, p := range got {
			byID[p.ID] = p
		}
		require.Len(t, byID, 3)
		assert.Equal(t, "Bakkerij Voorbeeld", byID[a.ID].Name)
		assert.Equal(t, []parties.Origin{{Source: parties.SourceWooCommerce}}, byID[a.ID].Origins)
		assert.Equal(t, "Jan Voorbeeld", byID[b.ID].Name)
		assert.Equal(t, "Jan@Voorbeeld.nl", byID[b.ID].Email, "the billing email when it has none of its own")
		assert.Equal(t, []parties.Origin{{Source: parties.SourceBookkeepingImport, ConnectionID: "adm-1"}}, byID[b.ID].Origins)
		assert.Equal(t, "NL91ABNA0417164300", byID[c.ID].IBAN)

		got, err = repo.ByKeys(ctx, parties.Customer, nil, nil, []string{"NL91ABNA0417164300"}, nil)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, c.ID, got[0].ID)
		got, err = repo.ByKeys(ctx, parties.Customer, nil, nil, nil, nil)
		require.NoError(t, err)
		assert.Empty(t, got)

		all, err := repo.All(ctx, parties.Customer)
		require.NoError(t, err)
		assert.Len(t, all, 4)

		s := newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "Groothandel Noord", Email: "Facturen@Noord.nl",
			Details: suppliersDomain.Details{VATNumber: "NL123456782B01", Postcode: "9999 ZZ"}})
		sup, err := repo.ByKeys(ctx, parties.Supplier, []string{"NL123456782B01"}, nil, nil, []string{"facturen@noord.nl"})
		require.NoError(t, err)
		require.Len(t, sup, 1)
		assert.Equal(t, s.ID, sup[0].ID)
		assert.Equal(t, "9999 ZZ", sup[0].Postcode)
		_, err = repo.ByKeys(ctx, "other", nil, nil, nil, nil)
		assert.ErrorIs(t, err, parties.ErrUnknownKind)
		return nil
	}))
}

// A name is looked up as it compares (legal form, case, accents and
// punctuation aside), through the trigram index on the supplier's name.
func TestPartyRepo_ByName(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewPartyRepo(db)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		bare := newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "Harbour Páper"})
		withVAT := newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "harbour-paper B.V.",
			Details: suppliersDomain.Details{VATNumber: "NL123456782B01", Postcode: "1011 AB"}})
		newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "Harbour Papers Trading"})
		newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "Other Paper"})

		got, err := repo.ByName(ctx, parties.Supplier, "HARBOUR PAPER GmbH")
		require.NoError(t, err)
		ids := []string{}
		for _, p := range got {
			ids = append(ids, p.ID)
		}
		assert.ElementsMatch(t, []string{bare.ID, withVAT.ID}, ids)
		for _, p := range got {
			if p.ID == withVAT.ID {
				assert.Equal(t, "NL123456782B01", p.VATNumber)
				assert.Equal(t, "1011 AB", p.Postcode)
			}
		}

		got, err = repo.ByName(ctx, parties.Supplier, "AB")
		require.NoError(t, err)
		assert.Empty(t, got, "a name too short to tell anything")
		_, err = repo.ByName(ctx, "other", "Harbour Paper")
		assert.ErrorIs(t, err, parties.ErrUnknownKind)
		return nil
	}))
}

// Looking a name up among many suppliers goes by the trigram index on the
// name, not through every supplier.
func TestPartyRepo_ByName_uses_the_index(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	repo := repositories.NewPartyRepo(db)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Exec(`INSERT INTO suppliers (tenant_id, name) SELECT ?, 'Supplier ' || g || ' Trading' FROM generate_series(1, ?) g`, tid, volume(20000, 500)).Error)
		newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "Harbour Paper"})
		require.NoError(t, tx(ctx).Exec(`ANALYZE suppliers`).Error)
		var plan []string
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT id FROM suppliers WHERE immutable_unaccent(name) ILIKE immutable_unaccent(?)`, "%harbour%").Scan(&plan).Error)
		assert.Contains(t, strings.Join(plan, "\n"), "idx_suppliers_name_trgm")
		start := time.Now()
		got, err := repo.ByName(ctx, parties.Supplier, "Harbour Paper B.V.")
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assertNotSlow(t, time.Since(start), time.Second, "one name among %d suppliers", volume(20000, 500))
		return nil
	}))
}

func TestPartyRepo_external_refs(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewPartyRepo(db)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		c := newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "Jan"})
		other := newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "Piet"})
		ref := dedupe.Ref{Entity: "customer", EntityID: c.ID, Source: parties.SourceWooCommerce, ExternalID: "77"}
		require.NoError(t, repo.Add(ctx, []dedupe.Ref{ref}))
		require.NoError(t, repo.Add(ctx, []dedupe.Ref{{Entity: "customer", EntityID: other.ID, Source: parties.SourceWooCommerce, ExternalID: "77"}}),
			"a source's id already kept stays on its record")
		got, err := repo.Lookup(ctx, "customer", parties.SourceWooCommerce, "", []string{"77", "78"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"77": c.ID}, got)
		refs, err := repo.Of(ctx, "customer", c.ID)
		require.NoError(t, err)
		assert.Equal(t, []dedupe.Ref{ref}, refs)

		found, err := repositories.NewCustomerRepo(nil).FindByWooCustomerID(ctx, 77)
		require.NoError(t, err)
		require.NotNil(t, found, "a web shop id kept as a source id finds the customer")
		assert.Equal(t, c.ID, found.ID)

		require.NoError(t, repositories.NewCustomerRepo(nil).Delete(ctx, c.ID))
		assert.Zero(t, count(t, ctx, `SELECT count(*) FROM external_refs`), "the refs go with the customer")
		return nil
	}))
}

func TestPartyRepo_Bookings(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	chart := seedJournalChart(t, db, ctx, tid)
	repo := repositories.NewPartyRepo(db)
	jr := repositories.NewJournalRepo(db)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		c := newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "Jan"})
		auto := func(src string, d time.Time) *journal.Entry {
			e := entry(tid, journal.KindAuto, d, journal.Line{AccountID: chart.bank, AmountMinor: 100, CustomerID: &c.ID},
				journal.Line{AccountID: chart.sales, AmountMinor: -100})
			e.Source = &journal.Source{Type: "sales_invoice", ID: src, Version: 1}
			require.NoError(t, jr.Insert(ctx, e))
			return e
		}
		standing := auto("11111111-1111-4111-8111-111111111111", jday(3, 2))
		gone := auto("22222222-2222-4222-8222-222222222222", jday(3, 3))
		rev, err := gone.Reverse(jday(3, 4), time.Now().UTC())
		require.NoError(t, err)
		require.NoError(t, jr.Insert(ctx, rev))
		manual := entry(tid, journal.KindManual, jday(3, 5), journal.Line{AccountID: chart.bank, AmountMinor: 5, CustomerID: &c.ID},
			journal.Line{AccountID: chart.sales, AmountMinor: -5})
		require.NoError(t, jr.Insert(ctx, manual))

		got, err := repo.Bookings(ctx, parties.Customer, c.ID)
		require.NoError(t, err)
		require.Len(t, got, 2, "neither the reversed entry nor its reversal")
		assert.Equal(t, parties.Booking{EntryID: standing.ID, Auto: true, Date: jday(3, 2), SourceType: "sales_invoice",
			SourceID: "11111111-1111-4111-8111-111111111111"}, got[0])
		assert.Equal(t, manual.ID, got[1].EntryID)
		assert.False(t, got[1].Auto)
		none, err := repo.Bookings(ctx, parties.Supplier, c.ID)
		require.NoError(t, err)
		assert.Empty(t, none)
		return nil
	}))
}

func TestCustomerRepo_Merge_moves_everything_onto_the_one_kept(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	cr := repositories.NewCustomerRepo(db)
	wooKeep, wooDrop := int64(5), int64(6)
	var keep, drop *customersDomain.Customer
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		keep = newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "Jan", Email: "jan@voorbeeld.nl", ClientNumber: "1001",
			WooCustomerID: &wooKeep, Shipping: customersDomain.Address{Address1: "Dorpsstraat 1"}})
		drop = newPartyCustomer(t, ctx, customersDomain.Customer{FirstName: "J.", Email: "jan@voorbeeld.nl", ClientNumber: "1002",
			WooCustomerID: &wooDrop, PhoneE164: "31612345678", Shipping: customersDomain.Address{Address1: "Kerkweg 9"}})
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		exec(`INSERT INTO invoices (tenant_id, currency, customer_id) VALUES (?, 'EUR', ?), (?, 'EUR', ?)`, tid, drop.ID, tid, keep.ID)
		exec(`INSERT INTO quotes (tenant_id, reference_text, quote_date, customer_id) VALUES (?, 'Q', '2026-03-01', ?)`, tid, drop.ID)
		exec(`INSERT INTO customer_contact_persons (tenant_id, customer_id, first_name) VALUES (?, ?, 'Anna')`, tid, drop.ID)
		exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id) VALUES (?, 'adm', 'customer', 'c-1', ?)`, tid, drop.ID)
		exec(`INSERT INTO external_refs (tenant_id, entity, entity_id, source, external_id) VALUES (?, 'customer', ?, 'pos', 'p-1')`, tid, drop.ID)
		var def1, def2 string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO custom_field_definitions (tenant_id, entity, key, labels, type) VALUES (?, 'customer', 'a', '{"en":"A"}', 'text') RETURNING id`, tid).Scan(&def1).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO custom_field_definitions (tenant_id, entity, key, labels, type) VALUES (?, 'customer', 'b', '{"en":"B"}', 'text') RETURNING id`, tid).Scan(&def2).Error)
		exec(`INSERT INTO custom_field_values (tenant_id, definition_id, entity_id, value_text) VALUES (?, ?, ?, 'mine'), (?, ?, ?, 'theirs'), (?, ?, ?, 'only theirs')`,
			tid, def1, keep.ID, tid, def1, drop.ID, tid, def2, drop.ID)

		merged := keep.MergedWith(*drop)
		require.NoError(t, cr.Merge(ctx, &merged, drop.ID))

		_, err := cr.FindByID(ctx, drop.ID)
		assert.ErrorIs(t, err, customersDomain.ErrCustomerNotFound)
		got, err := cr.FindByID(ctx, keep.ID)
		require.NoError(t, err)
		assert.Equal(t, "31612345678", got.PhoneE164, "the removed one's unique phone moves over")
		assert.Equal(t, "1001", got.ClientNumber)
		assert.Equal(t, wooKeep, *got.WooCustomerID)
		byWoo, err := cr.FindByWooCustomerID(ctx, wooDrop)
		require.NoError(t, err)
		require.NotNil(t, byWoo, "the other web shop id still finds it")
		assert.Equal(t, keep.ID, byWoo.ID)

		assert.Equal(t, 2, count(t, ctx, `SELECT count(*) FROM invoices WHERE customer_id = ?`, keep.ID))
		assert.Equal(t, 1, count(t, ctx, `SELECT count(*) FROM quotes WHERE customer_id = ?`, keep.ID))
		assert.Equal(t, 1, count(t, ctx, `SELECT count(*) FROM customer_contact_persons WHERE customer_id = ?`, keep.ID))
		assert.Equal(t, 2, count(t, ctx, `SELECT count(*) FROM customer_shipping_addresses WHERE customer_id = ?`, keep.ID))
		assert.Equal(t, 1, count(t, ctx, `SELECT count(*) FROM customer_shipping_addresses WHERE customer_id = ? AND is_default`, keep.ID))
		assert.Equal(t, 1, count(t, ctx, `SELECT count(*) FROM moneybird_import_links WHERE target_id = ?`, keep.ID))
		assert.Equal(t, 2, count(t, ctx, `SELECT count(*) FROM external_refs WHERE entity_id = ?`, keep.ID))
		var values []string
		require.NoError(t, tx(ctx).Raw(`SELECT value_text FROM custom_field_values WHERE entity_id = ? ORDER BY value_text`, keep.ID).Scan(&values).Error)
		assert.Equal(t, []string{"mine", "only theirs"}, values, "the kept one's own value wins")
		assert.Zero(t, count(t, ctx, `SELECT count(*) FROM custom_field_values WHERE entity_id = ?`, drop.ID))
		return nil
	}))
}

func TestSupplierRepo_Merge_moves_everything_onto_the_one_kept(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	sr := repositories.NewSupplierRepo(db)
	chart := seedJournalChart(t, db, ctx, tid)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		keep := newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "Groothandel Noord"})
		drop := newPartySupplier(t, ctx, suppliersDomain.Supplier{Name: "Groothandel Noord BV", Email: "facturen@noord.nl"})
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		exec(`INSERT INTO incoming_documents (tenant_id, kind, currency, supplier_id) VALUES (?, 'receipt', 'EUR', ?)`, tid, drop.ID)
		exec(`INSERT INTO purchase_orders (tenant_id, supplier_id) VALUES (?, ?)`, tid, drop.ID)
		exec(`INSERT INTO supplier_memories (tenant_id, supplier_id, kind, description_key, ledger_account_id)
			VALUES (?, ?, 'receipt', 'koffie', ?), (?, ?, 'receipt', 'koffie', ?), (?, ?, 'receipt', 'thee', ?)`,
			tid, keep.ID, chart.rent, tid, drop.ID, chart.rent, tid, drop.ID, chart.rent)
		exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id) VALUES (?, 'adm', 'supplier', 's-1', ?)`, tid, drop.ID)

		merged := keep.MergedWith(*drop)
		require.NoError(t, sr.Merge(ctx, &merged, drop.ID))
		assert.ErrorIs(t, sr.Merge(ctx, &merged, drop.ID), suppliersDomain.ErrSupplierNotFound)

		got, err := sr.FindByID(ctx, keep.ID)
		require.NoError(t, err)
		assert.Equal(t, "Groothandel Noord", got.Name)
		assert.Equal(t, "facturen@noord.nl", got.Email)
		assert.Zero(t, count(t, ctx, `SELECT count(*) FROM suppliers WHERE id = ?`, drop.ID))
		assert.Equal(t, 1, count(t, ctx, `SELECT count(*) FROM incoming_documents WHERE supplier_id = ?`, keep.ID))
		assert.Equal(t, 1, count(t, ctx, `SELECT count(*) FROM purchase_orders WHERE supplier_id = ?`, keep.ID))
		assert.Equal(t, 2, count(t, ctx, `SELECT count(*) FROM supplier_memories WHERE supplier_id = ?`, keep.ID))
		assert.Equal(t, 1, count(t, ctx, `SELECT count(*) FROM moneybird_import_links WHERE target_id = ? AND kind = 'supplier'`, keep.ID))
		return nil
	}))
}

// The duplicates list reads every party at once: on a shop with 10k
// customers it must stay one quick query, not one per customer.
func TestPartyRepo_All_is_quick_on_many_customers(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	n := volume(10000, 1000)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO customers (tenant_id, first_name, last_name, email, vat_number, billing_postcode, client_number, date_created, date_modified)
			SELECT ?, 'Klant', 'Nummer ' || g, 'klant' || g || '@voorbeeld.nl', CASE WHEN g % 100 = 0 THEN 'NL000000000B01' ELSE '' END,
				'1234AB', 'C' || g, NOW(), NOW() FROM generate_series(1, ?) g`, tid, n).Error
	}))
	repo := repositories.NewPartyRepo(db)
	// One query, whatever the number of customers: never one per customer.
	reads := queryPlans(t, ctx, db, func(ctx context.Context) error {
		_, err := repo.All(ctx, parties.Customer)
		return err
	})
	assert.LessOrEqual(t, len(reads), 3, "queries for %d customers", n)

	start := time.Now()
	var all []parties.Party
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		all, err = repo.All(ctx, parties.Customer)
		return err
	}))
	pairs := parties.Suspected(parties.Customer, all)
	elapsed := time.Since(start)
	assert.Len(t, all, n)
	assert.Len(t, pairs, n/100-1, "those sharing a VAT number pair with the first")
	assertNotSlow(t, elapsed, 3*time.Second)
}
