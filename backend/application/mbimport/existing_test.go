package mbimport_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// A purchase that is a document already here (the same file uploaded or
// mailed before, or the same supplier, number and total) is linked to it,
// not stored again; the import's link points at it.
func TestRunDue_links_a_purchase_stored_already(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"payments": []`, `"total_price_incl_tax": "121.0", "payments": [{"id": 3, "payment_date": "2026-02-04", "price": "121"}]`, 1)
	f.shop.stored = map[string]storedDoc{"INV-9": {id: "here-1", linked: appmb.LinkedPurchase{Booked: true}}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Empty(t, f.shop.purchases, "not stored twice")
	assert.Equal(t, []string{"100/40/12100"}, f.shop.lookups)
	assert.Equal(t, []string{"here-1"}, f.shop.linked)
	assert.Equal(t, "here-1", f.store.links["100/purchase/40"])
	assert.Contains(t, f.shop.payments, "here-1:2026-02-04:12100", "its payment comes in on the document here")
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Zero(t, st.ProblemCount, "a note, not a problem")
}

// A document here with payments of its own does not take the import's:
// it is never paid twice.
func TestRunDue_a_linked_purchase_paid_here_takes_no_payments(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"payments": []`, `"payments": [{"id": 3, "payment_date": "2026-02-04", "price": "121"}]`, 1)
	f.shop.stored = map[string]storedDoc{"INV-9": {id: "here-1", linked: appmb.LinkedPurchase{Booked: true, Payments: true}}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Equal(t, []string{"100/40/?"}, f.shop.lookups, "no total in the record")
	for _, p := range f.shop.payments {
		assert.NotContains(t, p, "here-1")
	}
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	var msgs []string
	for _, n := range st.Problems {
		msgs = append(msgs, n.Message)
	}
	assert.Contains(t, strings.Join(msgs, "|"), "linked to it, not stored again; it has payments here already")
}

// A sales invoice that is one stored already, from any source (an order
// rule's invoice with the same number and total), is linked to it, not
// stored or booked again; its payment comes in on it while it has none.
func TestRunDue_links_a_sales_invoice_stored_already(t *testing.T) {
	f := setUp(t)
	f.reader.records["sales_invoices"][0] = strings.Replace(f.reader.records["sales_invoices"][0],
		`"currency": "EUR"`, `"currency": "EUR", "total_price_incl_tax": "30.25"`, 1)
	f.shop.sales = map[string]appmb.ExistingSale{"2026-0001": {InvoiceID: "here-7"}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Nil(t, invoiceNumbered(f, "2026-0001"), "not stored twice")
	assert.NotNil(t, invoiceNumbered(f, "2026-0002"))
	require.NotEmpty(t, f.shop.saleLookups)
	assert.Equal(t, []string{"100/10/2026-0001/3025", "100/12/2026-0002/?"}, f.shop.saleLookups[0], "one lookup for the batch; the draft left out")
	assert.Equal(t, []string{"here-7"}, f.shop.saleLinks)
	assert.Equal(t, "here-7", f.store.links["100/sales_invoice/10"])
	assert.Equal(t, "here-7", f.store.links["100/original/10"], "its PDF stays out")
	assert.Contains(t, f.shop.payments, "here-7:2026-02-10:3025", "its payment comes in on the invoice here")
	assert.Contains(t, notes(t, f)["10"], "linked to it, not booked again")
	assert.Zero(t, problemCount(t, f))
}

// An invoice here with payments of its own does not take the import's.
func TestRunDue_a_linked_sale_paid_here_takes_no_payments(t *testing.T) {
	f := setUp(t)
	f.shop.sales = map[string]appmb.ExistingSale{"2026-0001": {InvoiceID: "here-7", Paid: true}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	for _, p := range f.shop.payments {
		assert.NotContains(t, p, "here-7")
	}
	assert.Contains(t, notes(t, f)["10"], "it has payments here already")
}

// A sale invoiced elsewhere is looked for by its reference, its number.
func TestRunDue_links_a_sale_invoiced_elsewhere_stored_already(t *testing.T) {
	f := setUp(t)
	f.reader.records["external_sales_invoices"] = []string{
		`{"id": 85, "contact_id": 30, "reference": "POS-17", "date": "2026-07-01", "state": "paid", "currency": "EUR", "total_price_incl_tax": "12.1",
		  "details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "10"}],
		  "payments": [], "attachments": [{"id": 91, "filename": "pos-17.pdf", "content_type": "application/pdf"}]}`,
	}
	f.shop.sales = map[string]appmb.ExistingSale{"POS-17": {InvoiceID: "here-8"}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Nil(t, invoiceNumbered(f, "POS-17"))
	assert.Equal(t, "here-8", f.store.links["100/external_sales_invoice/85"])
	assert.Contains(t, f.shop.saleLinks, "here-8")
}

// A bank transaction the account has already from the bank (a live
// connection read before the import) is taken in as that row: no second
// row, the import's link points at it, and it is matched as the books
// matched it. The account that is not a bank account is not asked about.
func TestRunDue_adopts_a_bank_row_on_the_account_already(t *testing.T) {
	f := setUp(t)
	f.reader.records["financial_mutations"] = append(f.reader.records["financial_mutations"],
		`{"id": 62, "financial_account_id": 50, "date": "2026-02-12", "amount": "-12.5", "message": "new"}`)
	f.shop.bankRows = map[mbimport.ID]string{"60": "bank-row-1"}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	require.Len(t, f.shop.txLookups, 1, "one lookup for the batch")
	assert.ElementsMatch(t, []string{"60/bank-1/2026-02-10/3025", "62/bank-1/2026-02-12/-1250"}, f.shop.txLookups[0])
	assert.Equal(t, []string{"bank-row-1"}, f.shop.adopted)
	require.Len(t, f.shop.txs, 1, "only the transaction the account did not have is added")
	assert.Equal(t, int64(-1250), f.shop.txs[0].AmountMinor)
	assert.Equal(t, "bank-row-1", f.store.links["100/financial_mutation/60"])
	assert.Equal(t, "bank-row-1", f.store.links["100/financial_mutation_matched/60"])
	assert.Contains(t, notes(t, f)["60"], "not added again")

	// Run again: the linked transaction is not looked up or adopted again.
	_, err = f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Equal(t, []string{"bank-row-1"}, f.shop.adopted)
	assert.Len(t, f.shop.txs, 1)
}

// A sales invoice numbered as one of the shop's orders, without an order
// reference, is the invoice the shop's order rules made for that order
// (under the shop's own number) when its total is the same: it is linked
// to it, not booked again. With another total it is another sale.
func TestRunDue_links_a_sale_numbered_as_an_invoiced_order(t *testing.T) {
	for _, tc := range []struct {
		name   string
		gross  int64
		linked bool
	}{{"same total", 3025, true}, {"another total", 4000, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := setUp(t)
			f.reader.records["sales_invoices"][0] = strings.Replace(f.reader.records["sales_invoices"][0],
				`"currency": "EUR"`, `"currency": "EUR", "total_price_incl_tax": "30.25"`, 1)
			f.shop.orders = map[string]appmb.OrderMatch{"2026-0001": {OrderID: "order-1", InvoiceID: "rule-inv-1",
				InvoiceCurrency: "EUR", InvoiceGrossMinor: tc.gross}}
			_, err := f.svc.Start(ownerCtx(), "good", "100")
			require.NoError(t, err)
			require.NoError(t, f.svc.RunDue(context.Background()))

			if tc.linked {
				assert.Nil(t, invoiceNumbered(f, "2026-0001"), "not stored twice")
				assert.Equal(t, "rule-inv-1", f.store.links["100/sales_invoice/10"])
				assert.Contains(t, notes(t, f)["10"], "numbered as order")
			} else {
				assert.NotNil(t, invoiceNumbered(f, "2026-0001"))
			}
		})
	}
}
