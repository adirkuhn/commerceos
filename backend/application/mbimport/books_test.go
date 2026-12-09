package mbimport_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// booksAdministration adds what the books need to match the source's: a
// car bought on a lease, its write-off accounts, VAT paid, money to be
// classified, and bank transactions that paid documents.
func booksAdministration(f *fixture) {
	r := f.reader
	r.lists["ledger_accounts"] = append(r.lists["ledger_accounts"],
		`{"id": 80, "name": "Company car", "account_type": "non_current_assets", "account_id": "0400", "taxonomy_item": {"code": "BMvaTevVvp"}}`,
		`{"id": 81, "name": "Company car depreciation to date", "account_type": "non_current_assets", "account_id": "0410", "parent_id": 80, "taxonomy_item": {"code": "BMvaTevCae"}}`,
		`{"id": 82, "name": "Company car depreciation", "account_type": "expenses", "account_id": "4410", "taxonomy_item": {"code": "WAfsAmvTev"}}`,
		`{"id": 83, "name": "VAT paid", "account_type": "current_liabilities", "account_id": "1790", "taxonomy_item": {"code": "BSchBepBtwAfo"}}`,
		`{"id": 84, "name": "Payments to be classified", "account_type": "current_liabilities", "account_id": "1890", "taxonomy_item": {"code": "BLimKruSto"}}`,
		`{"id": 85, "name": "Lease liability", "account_type": "non_current_liabilities", "account_id": "0700", "taxonomy_item": {"code": "BLasFlv"}}`,
	)
	r.lists["assets"] = append(r.lists["assets"],
		`{"id": 71, "name": "Company car", "ledger_account_id": 80, "purchase_date": "2026-01-14", "purchase_value": "15000.0",
		  "value_change_plan": {"active": true, "lifespan_in_years": "5.0", "residual_value": "3000.0", "monthly_depreciation": "200.0"},
		  "value_changes": [{"type": "linear", "date": "2026-01-31", "amount": "-116.13"}], "sources": [{"detail_id": 401}], "disposal": null}`)
	r.records["documents/purchase_invoices"] = []string{
		// Hosting paid from the bank; the bank transaction is mutation 62.
		`{"id": 40, "contact_id": 31, "reference": "INV-9", "date": "2026-02-03", "state": "paid", "currency": "EUR",
		  "details": [{"id": 400, "ledger_account_id": 2, "tax_rate_id": 22, "amount_decimal": "1", "description": "Ads", "price": "100"}],
		  "payments": [{"id": 5, "invoice_type": "Document", "invoice_id": 40, "payment_date": "2026-02-12", "price": "121.0", "financial_mutation_id": 62, "ledger_account_id": 4}],
		  "attachments": []}`,
		// A car paid from the lease, with a part marked paid to be classified.
		`{"id": 41, "contact_id": 31, "reference": "CAR-1", "date": "2026-01-14", "state": "paid", "currency": "EUR",
		  "details": [{"id": 401, "ledger_account_id": 80, "tax_rate_id": 22, "amount_decimal": "1", "description": "Car", "price": "15000"}],
		  "payments": [{"id": 6, "invoice_type": "Document", "invoice_id": 41, "payment_date": "2026-01-14", "price": "18000.0", "ledger_account_id": 85},
		               {"id": 7, "invoice_type": "Document", "invoice_id": 41, "payment_date": "2026-01-20", "price": "150.0", "ledger_account_id": 84}],
		  "attachments": []}`,
	}
	r.records["financial_mutations"] = append(r.records["financial_mutations"],
		`{"id": 62, "financial_account_id": 50, "date": "2026-02-12", "amount": "-121.0",
		  "payments": [{"id": 5, "invoice_type": "Document", "invoice_id": 40, "payment_date": "2026-02-12", "price": "121.0", "financial_mutation_id": 62}]}`,
		`{"id": 63, "financial_account_id": 50, "date": "2026-04-30", "amount": "-50.0",
		  "payments": [{"id": 8, "invoice_type": "VatDocument", "invoice_id": 900, "payment_date": "2026-04-30", "price": "50.0", "financial_mutation_id": 63}]}`,
		`{"id": 64, "financial_account_id": 50, "date": "2026-03-01", "amount": "-7.5",
		  "ledger_account_bookings": [{"id": 9, "ledger_account_id": 2, "price": "-7.5"}]}`,
		`{"id": 65, "financial_account_id": 50, "date": "2026-02-10", "amount": "30.25",
		  "payments": [{"id": 1, "invoice_type": "SalesInvoice", "invoice_id": 10, "payment_date": "2026-02-10", "price": "30.25", "financial_mutation_id": 65}]}`,
		`{"id": 66, "financial_account_id": 50, "date": "2026-03-02", "amount": "-20.0",
		  "payments": [{"id": 10, "invoice_type": "Document", "invoice_id": 999, "payment_date": "2026-03-02", "price": "20.0", "financial_mutation_id": 66}]}`,
		`{"id": 67, "financial_account_id": 50, "date": "2024-05-01", "amount": "10.0", "message": "two years back"}`,
	)
}

func importAll(t *testing.T, f *fixture) {
	t.Helper()
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	require.Equal(t, mbimport.Done, f.job().State, f.job().LastError)
}

func TestImport_reads_bank_transactions_of_every_year(t *testing.T) {
	f := setUp(t)
	booksAdministration(f)
	importAll(t, f)

	var messages []string
	for _, tx := range f.shop.txs {
		messages = append(messages, tx.Description)
	}
	assert.Contains(t, messages, "two years back", "not only this year's")
	assert.Equal(t, 1, f.reader.calls["syncin:financial_mutations:201801..202712"])
	assert.Equal(t, 1, f.reader.calls["syncin:financial_mutations:200801..201712"], "looked one period further back")
	assert.Zero(t, f.reader.calls["syncin:financial_mutations:199801..200712"], "and stopped at the first with none")
}

func TestImport_matches_bank_transactions_as_the_source_books_did(t *testing.T) {
	f := setUp(t)
	booksAdministration(f)
	importAll(t, f)

	txOf := map[string]string{}
	for i, tx := range f.shop.txs {
		txOf[fmt.Sprintf("%s %d", tx.Date.Format("2006-01-02"), tx.AmountMinor)] = fmt.Sprintf("tx-%d", i+1)
	}
	assert.Contains(t, f.shop.matched, txOf["2026-02-12 -12100"]+">recorded incoming doc-1:2026-02-12:12100", "the bill's payment comes with its transaction")
	assert.Contains(t, f.shop.matched, txOf["2026-04-30 -5000"]+">category acc-1790 -5000", "a VAT return paid")
	assert.Contains(t, f.shop.matched, txOf["2026-03-01 -750"]+">category acc-4700 -750", "booked on a category")
	assert.Contains(t, f.shop.matched, txOf["2026-02-10 3025"]+">recorded invoice inv-1:2026-02-10:3025", "the sale's payment")
	assert.Len(t, f.shop.matched, 4, "nothing paid twice; the unknown document left to sort out")

	var problems []string
	ps, _, _ := f.store.Problems(context.Background(), f.job().ID, 50)
	for _, p := range ps {
		problems = append(problems, string(p.SourceID)+": "+p.Message)
	}
	assert.Contains(t, problems, "66: a payment it made was not matched: the document it paid did not come in; match it by hand")
}

func TestImport_books_purchase_lines_and_payments_where_the_source_did(t *testing.T) {
	f := setUp(t)
	booksAdministration(f)
	importAll(t, f)

	require.Len(t, f.shop.purchases, 2)
	car := f.shop.purchases[1]
	require.NotNil(t, car.Lines[0].LedgerAccountID)
	assert.Equal(t, "acc-0400", *car.Lines[0].LedgerAccountID, "the car on its asset account, not waiting to be sorted out")
	assert.Contains(t, f.shop.payments, "doc-2:2026-01-14:1800000@acc-0700", "paid from the lease")
	assert.Contains(t, f.shop.payments, "doc-2:2026-01-20:15000", "money to be classified waits for its bank transaction")
}

func TestImport_takes_assets_with_the_source_accounts_and_first_month(t *testing.T) {
	f := setUp(t)
	booksAdministration(f)
	importAll(t, f)

	require.Len(t, f.shop.assets, 2)
	laptop, car := f.shop.assets[0], f.shop.assets[1]
	assert.Empty(t, laptop.DepreciationAccountID, "no write-off accounts beside it: the shop's roles")
	assert.False(t, laptop.ProrateFirstMonth)
	assert.Equal(t, "acc-0400", car.AssetAccountID)
	assert.Equal(t, "acc-0410", car.DepreciationAccountID)
	assert.Equal(t, "acc-4410", car.ExpenseAccountID)
	assert.True(t, car.ProrateFirstMonth)
}

func TestImport_puts_right_what_an_earlier_import_took_in(t *testing.T) {
	f := setUp(t)
	booksAdministration(f)
	// An earlier import took the car, the hosting bill, a bank transaction
	// and the car asset in the old way: nothing marked, payments waiting.
	ctx := ownerCtx()
	for kind, links := range map[string]map[mbimport.ID]string{
		"purchase": {"40": "doc-old-40", "41": "doc-old-41"}, "financial_mutation": {"62": "tx-old"}, "asset": {"71": "asset-old"},
	} {
		for src, dst := range links {
			require.NoError(t, f.store.SaveLink(ctx, "100", mbimport.Link{Kind: kind, SourceID: src, TargetID: dst}))
		}
	}
	f.shop.waiting = map[string]bool{"doc-old-40:2026-02-12:12100": true, "doc-old-41:2026-01-14:1800000": true}

	importAll(t, f)

	assert.Equal(t, map[int]string{0: "acc-0400"}, f.shop.filled["doc-old-41"], "the car line gets its asset account")
	assert.NotContains(t, f.shop.filled, "doc-old-40", "costs were booked already")
	assert.Equal(t, []string{"doc-old-41:2026-01-14:1800000@acc-0700"}, f.shop.booked, "the lease payment")
	assert.Contains(t, f.shop.matched, "tx-old>recorded incoming doc-old-40:2026-02-12:12100")
	car := f.shop.updated["asset-old"]
	assert.Equal(t, "acc-0410", car.DepreciationAccountID)
	assert.True(t, car.ProrateFirstMonth)
	for _, p := range f.shop.purchases {
		assert.NotEqual(t, "CAR-1", p.Reference, "not taken in twice")
	}

	// Put right once: a later run leaves them be.
	f.shop.filled, f.shop.booked, f.shop.updated = nil, nil, nil
	importAll(t, f)
	assert.Empty(t, f.shop.filled)
	assert.Empty(t, f.shop.booked)
	assert.Empty(t, f.shop.updated)
}

func TestImport_leaves_a_transaction_matched_already_as_it_is(t *testing.T) {
	f := setUp(t)
	booksAdministration(f)
	require.NoError(t, f.store.SaveLink(ownerCtx(), "100", mbimport.Link{Kind: "financial_mutation", SourceID: "64", TargetID: "tx-by-hand"}))
	f.shop.matchedTx = map[string]bool{"tx-by-hand": true}

	importAll(t, f)

	for _, m := range f.shop.matched {
		assert.NotContains(t, m, "tx-by-hand")
	}
}

var _ appmb.Targets = (*targets)(nil)
