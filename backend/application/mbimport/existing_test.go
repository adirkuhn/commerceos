package mbimport_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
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
