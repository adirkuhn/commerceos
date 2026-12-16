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

// notes are the import's notes by Moneybird id; problemsOf its problems.
func notes(t *testing.T, f *fixture) map[mbimport.ID]string {
	t.Helper()
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	out := map[mbimport.ID]string{}
	for _, p := range st.Problems {
		if p.Note {
			out[p.SourceID] = p.Message
		}
	}
	return out
}

func problemCount(t *testing.T, f *fixture) int {
	t.Helper()
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	return st.ProblemCount
}

func invoiceNumbered(f *fixture, number string) *appmb.SalesInvoice {
	for i := range f.shop.invoices {
		if f.shop.invoices[i].Number == number {
			return &f.shop.invoices[i]
		}
	}
	return nil
}

func TestRunDue_takes_in_sales_invoiced_elsewhere(t *testing.T) {
	f := setUp(t)
	f.reader.records["external_sales_invoices"] = []string{
		// A till's sale, prices with VAT, paid: no order here.
		`{"id": 80, "contact_id": 30, "reference": "POS-1700000000001", "date": "2026-07-01", "due_date": "2026-07-01", "state": "paid",
		  "currency": "EUR", "prices_are_incl_tax": true,
		  "details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "12.1"}],
		  "payments": [{"id": 1, "payment_date": "2026-07-01", "price": "12.1"}, {"id": 2, "payment_date": "2026-07-01", "price": "0"}], "attachments": []}`,
		// A webshop order that is here, not invoiced yet.
		`{"id": 81, "contact_id": 30, "reference": "WEB-12", "date": "2026-07-02", "state": "open", "prices_are_incl_tax": false,
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "10"}], "payments": []}`,
		// A till's order that is here and invoiced already.
		`{"id": 82, "contact_id": 30, "reference": "POS-1700000000002", "date": "2026-07-03", "state": "paid",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "10"}],
		  "payments": [{"id": 3, "payment_date": "2026-07-03", "price": "12.1"}]}`,
		// Not finished in Moneybird.
		`{"id": 83, "contact_id": 30, "reference": "POS-1700000000003", "date": "2026-07-04", "state": "new", "details": []}`,
		// The till sent the first sale twice.
		`{"id": 84, "contact_id": 30, "reference": "POS-1700000000001", "date": "2026-07-01", "state": "paid", "prices_are_incl_tax": true,
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "12.1"}], "payments": []}`,
		// In another currency, at the rate Moneybird booked it at.
		`{"id": 85, "contact_id": 30, "reference": "POS-1700000000005", "date": "2026-07-05", "state": "paid", "currency": "USD",
		  "total_price_incl_tax": "121.0", "total_price_incl_tax_base": "111.32",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "100"}],
		  "attachments": [{"id": 95, "filename": "receipt.pdf", "content_type": "application/pdf"}]}`,
	}
	f.reader.files["external_sales_invoices/85/attachments/95/download"] = "%PDF-85"
	f.shop.orders = map[string]appmb.OrderMatch{
		"WEB-12":            {OrderID: "ord-web"},
		"POS-1700000000002": {OrderID: "ord-pos", InvoiceID: "inv-own"},
	}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	require.Equal(t, mbimport.Done, f.job().State, f.job().LastError)

	till := invoiceNumbered(f, "POS-1700000000001")
	require.NotNil(t, till)
	assert.Equal(t, "POS-1700000000001", till.Reference)
	assert.True(t, till.PricesIncludeTax)
	assert.Nil(t, till.SalesOrderID, "no order here")
	assert.Equal(t, "cust-1", *till.CustomerID)
	assert.Equal(t, "sales_high", *till.Lines[0].VATCodeID, "VAT as on the shop's other sales")
	assert.Equal(t, "rev", *till.Lines[0].LedgerAccountID)

	web := invoiceNumbered(f, "WEB-12")
	require.NotNil(t, web)
	require.NotNil(t, web.SalesOrderID)
	assert.Equal(t, "ord-web", *web.SalesOrderID, "the order's invoice")

	assert.Nil(t, invoiceNumbered(f, "POS-1700000000002"), "its order is invoiced here: not booked again")
	assert.Equal(t, "inv-own", f.store.links["100/external_sales_invoice/82"], "linked to that invoice instead")
	assert.Nil(t, invoiceNumbered(f, "POS-1700000000003"), "not in Moneybird's books")

	twice := invoiceNumbered(f, "POS-1700000000001 (84)")
	require.NotNil(t, twice, "both are in Moneybird's books: both come in, told apart")

	usd := invoiceNumbered(f, "POS-1700000000005")
	require.NotNil(t, usd)
	require.NotNil(t, usd.FXRateMicros)
	assert.Equal(t, int64(1_086_957), *usd.FXRateMicros)
	require.NotNil(t, usd.Original)
	assert.Equal(t, "%PDF-85", string(usd.Original.Data), "the file Moneybird keeps with it is its original")

	tillID := ""
	for i, inv := range f.shop.invoices {
		if inv.Number == "POS-1700000000001" {
			tillID = "inv-" + string(rune('1'+i))
		}
	}
	assert.Contains(t, f.shop.payments, tillID+":2026-07-01:1210", "its payment, the zero one left out")
	require.Len(t, f.shop.orderQueries, 2, "one order query per batch: the sales invoices' numbers, then these")
	assert.Len(t, f.shop.orderQueries[1], 5, "each reference once")

	n := notes(t, f)
	assert.Equal(t, `order "POS-1700000000002" is invoiced here already; linked to that invoice, not booked again`, n["82"])
	assert.Equal(t, `not finished in Moneybird (new), so not in its books: left out`, n["83"])
	assert.Equal(t, `another invoice has the number "POS-1700000000001"; this one is "POS-1700000000001 (84)"`, n["84"])
	assert.Zero(t, problemCount(t, f))

	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	for _, s := range st.Job.Progress {
		if s.Kind == mbimport.StepExternalSalesInvoices {
			assert.Equal(t, mbimport.StepProgress{Kind: s.Kind, Total: 6, Done: 6}, s)
		}
	}

	// A second import takes in none of them again.
	before := len(f.shop.invoices)
	_, err = f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Len(t, f.shop.invoices, before)
}

func TestRunDue_links_a_webshop_invoice_to_its_order(t *testing.T) {
	f := setUp(t)
	f.reader.records["sales_invoices"] = append(f.reader.records["sales_invoices"],
		`{"id": 13, "contact_id": 30, "invoice_id": "2026-0003", "state": "paid", "invoice_date": "2026-03-02", "reference": "Order #1234",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "10"}]}`,
		// Moneybird invoiced the order twice.
		`{"id": 14, "contact_id": 30, "invoice_id": "2026-0004", "state": "paid", "invoice_date": "2026-03-03", "reference": "Order #1234",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "10"}]}`,
		// A refund names the order it refunds, which it does not invoice.
		`{"id": 15, "contact_id": 30, "invoice_id": "2026-0005", "state": "paid", "invoice_date": "2026-03-04", "reference": "Refund order #1234",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "-1", "description": "Carne Seca", "price": "10"}]}`,
		// A number two orders here have.
		`{"id": 16, "contact_id": 30, "invoice_id": "2026-0006", "state": "paid", "invoice_date": "2026-03-05", "reference": "77",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "10"}]}`)
	f.shop.orders = map[string]appmb.OrderMatch{"1234": {OrderID: "ord-1234"}, "77": {OrderID: "ord-a", Several: true}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	first := invoiceNumbered(f, "2026-0003")
	require.NotNil(t, first)
	require.NotNil(t, first.SalesOrderID)
	assert.Equal(t, "ord-1234", *first.SalesOrderID)
	assert.Nil(t, invoiceNumbered(f, "2026-0004"), "the order has its invoice: the second is linked to it")
	assert.Equal(t, f.store.links["100/sales_invoice/13"], f.store.links["100/sales_invoice/14"])
	assert.Equal(t, f.store.links["100/sales_invoice/14"], f.store.links["100/original/14"], "nor does its PDF come in")
	refund := invoiceNumbered(f, "2026-0005")
	require.NotNil(t, refund)
	assert.Nil(t, refund.SalesOrderID)
	several := invoiceNumbered(f, "2026-0006")
	require.NotNil(t, several)
	assert.Nil(t, several.SalesOrderID, "which order is meant is the shop's to say")

	n := notes(t, f)
	assert.Equal(t, `order "1234" is invoiced here already; linked to that invoice, not booked again`, n["14"])
	assert.Equal(t, `several orders here have the number "77"; recorded without linking it to one`, n["16"])
	assert.Zero(t, problemCount(t, f))
	assert.NotContains(t, strings.Join(f.shop.orderQueries[0], ","), "Refund", "a refund asks for no order")
}

func TestRunDue_a_purchase_not_processed_in_Moneybird_comes_in_unbooked(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/receipts"] = []string{
		`{"id": 45, "contact_id": 31, "reference": "R-1", "date": "2026-10-05", "state": "new", "currency": "EUR",
		  "details": [{"ledger_account_id": 2, "tax_rate_id": 22, "amount_decimal": "1", "description": "Ads", "price": "10"}],
		  "payments": [{"id": 7, "payment_date": "2026-10-05", "price": "12.1"}], "attachments": []}`,
	}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	require.Len(t, f.shop.purchases, 2, "it comes in, not left out")
	r := f.shop.purchases[1]
	assert.Equal(t, "receipt", r.Kind)
	assert.True(t, r.Unbooked, "to book by hand: Moneybird's books leave it out")
	assert.True(t, !f.shop.purchases[0].Unbooked, "a processed one is booked")
	assert.Equal(t, "doc-2", f.store.links["100/purchase/45"], "linked, so a second import passes it")
	assert.NotContains(t, f.shop.payments, "doc-2:2026-10-05:1210", "an unbooked document takes no payment")
	assert.Equal(t, "not processed in Moneybird yet, so not in its books: it came in unbooked; check it and book it here; its payments did not come in",
		notes(t, f)["45"])
	assert.Zero(t, problemCount(t, f))
}

func TestRunDue_reads_sales_invoiced_elsewhere_of_every_year(t *testing.T) {
	f := setUp(t)
	f.reader.records["external_sales_invoices"] = []string{
		// Last year's till sale: the source leaves it out of its list unless asked per period.
		`{"id": 86, "contact_id": 30, "reference": "POS-1700000000006", "date": "2025-12-30", "state": "paid", "prices_are_incl_tax": true,
		  "details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "1", "description": "Carne Seca", "price": "12.1"}],
		  "payments": [{"id": 6, "payment_date": "2025-12-30", "price": "12.1"}]}`,
	}
	importAll(t, f)

	assert.NotNil(t, invoiceNumbered(f, "POS-1700000000006"), "last year's sale came in")
	assert.Equal(t, 1, f.reader.calls["syncin:external_sales_invoices:201801..202712"], "read per period, not only the default list")
}
