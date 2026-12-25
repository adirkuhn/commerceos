package mbimport_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func i64(n int64) *int64 { return &n }

// runCharged imports the fixture's administration with these sales
// invoices and sales invoiced elsewhere, and a 9% sales code.
func runCharged(t *testing.T, sales, external []string) *fixture {
	t.Helper()
	f := setUp(t)
	f.shop.codes = append(f.shop.codes, vat.Code{ID: "sales_low", Kind: vat.Sales, RateBasisPoints: 900, Active: true})
	f.reader.lists["tax_rates"] = append(f.reader.lists["tax_rates"], `{"id": 9, "name": "9% btw", "percentage": "9.0", "tax_rate_type": "sales_invoice"}`)
	f.reader.records["sales_invoices"] = sales
	f.reader.records["external_sales_invoices"] = external
	f.reader.records["financial_mutations"] = nil
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	require.Equal(t, mbimport.Done, f.job().State, f.job().LastError)
	return f
}

func problemsOf(t *testing.T, f *fixture) map[mbimport.ID]string {
	t.Helper()
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	out := map[mbimport.ID]string{}
	for _, p := range st.Problems {
		if !p.Note {
			out[p.SourceID] = p.Message
		}
	}
	return out
}

// The example of #301: 4 x 1.3625 incl. 9% comes in as Moneybird charged
// it, 5.00 + 0.45 = 5.45, not 4 x 1.36 = 5.44; its unit price is kept to
// 4 decimals, and the payment of 5.45 comes in as paid.
func TestRunDue_keeps_the_amounts_moneybird_charged(t *testing.T) {
	f := runCharged(t, []string{
		`{"id": 10, "contact_id": 30, "invoice_id": "2026-0001", "state": "paid", "invoice_date": "2026-02-01", "currency": "EUR", "prices_are_incl_tax": true,
		  "total_price_excl_tax": "5.0", "total_price_incl_tax": "5.45",
		  "details": [{"ledger_account_id": 1, "tax_rate_id": 9, "amount_decimal": "4.0", "description": "Coffee", "price": "1.3625",
		               "total_price_excl_tax_with_discount": "5.0"}],
		  "tax_totals": [{"tax_rate_id": 9, "taxable_amount": "5.0", "tax_amount": "0.45"}],
		  "payments": [{"id": 1, "payment_date": "2026-02-10", "price": "5.45"}]}`,
	}, nil)

	require.Len(t, f.shop.invoices, 1)
	l := f.shop.invoices[0].Lines[0]
	assert.Equal(t, i64(500), l.NetMinor)
	assert.Equal(t, i64(45), l.VATMinor)
	assert.Equal(t, int64(13625), l.UnitPriceE4)
	assert.Equal(t, []string{"inv-1:2026-02-10:545"}, f.shop.payments)
	assert.Empty(t, problemsOf(t, f))
}

// A credit note and a sale invoiced elsewhere in another currency: the
// lines keep the amounts in the document's own currency, and a document
// whose lines still don't come to its total comes in, listed as a problem.
func TestRunDue_keeps_charged_amounts_of_credit_notes_and_sales_elsewhere(t *testing.T) {
	f := runCharged(t, []string{
		`{"id": 10, "contact_id": 30, "invoice_id": "2026-0002", "state": "open", "invoice_date": "2026-02-01", "prices_are_incl_tax": true,
		  "original_sales_invoice_id": 9, "total_price_incl_tax": "-5.45",
		  "details": [{"tax_rate_id": 9, "amount_decimal": "-4", "description": "Coffee", "price": "1.3625", "total_price_excl_tax_with_discount": "-5.0"}],
		  "tax_totals": [{"tax_rate_id": 9, "taxable_amount": "-5.0", "tax_amount": "-0.45"}]}`,
		// Moneybird's total is not what its lines come to.
		`{"id": 12, "contact_id": 30, "invoice_id": "2026-0003", "state": "open", "invoice_date": "2026-02-02", "total_price_incl_tax": "20.00",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "1", "description": "Service", "price": "10", "total_price_excl_tax_with_discount": "10"}],
		  "tax_totals": [{"tax_rate_id": 21, "taxable_amount": "10", "tax_amount": "2.10"}]}`,
	}, []string{
		`{"id": 85, "contact_id": 30, "reference": "POS-1", "date": "2026-07-05", "state": "paid", "currency": "USD", "prices_are_incl_tax": false,
		  "total_price_incl_tax": "12.82", "total_price_incl_tax_base": "11.79",
		  "details": [{"tax_rate_id": 21, "amount_decimal": "3", "description": "Tea", "price": "3.530001",
		               "total_price_excl_tax_with_discount": "10.590003", "total_price_excl_tax_with_discount_base": "9.74"}],
		  "tax_totals": [{"tax_rate_id": 21, "taxable_amount": "10.59", "taxable_amount_base": "9.74", "tax_amount": "2.23", "tax_amount_base": "2.05"}]}`,
	})

	credit := invoiceNumbered(f, "2026-0002")
	require.NotNil(t, credit)
	assert.Equal(t, i64(-500), credit.Lines[0].NetMinor)
	assert.Equal(t, i64(-45), credit.Lines[0].VATMinor)

	off := invoiceNumbered(f, "2026-0003")
	require.NotNil(t, off, "imported all the same")
	assert.Equal(t, i64(1000), off.Lines[0].NetMinor)
	assert.Equal(t, i64(210), off.Lines[0].VATMinor)

	sale := invoiceNumbered(f, "POS-1")
	require.NotNil(t, sale)
	assert.Equal(t, i64(1059), sale.Lines[0].NetMinor, "in dollars, the sale's own currency")
	assert.Equal(t, i64(223), sale.Lines[0].VATMinor)
	require.NotNil(t, sale.FXRateMicros)

	assert.Equal(t, map[mbimport.ID]string{"12": "the lines come to 12.10, Moneybird's total is 20.00; check the invoice"}, problemsOf(t, f))
}

// Purchases keep their exact price and are worked out as before: no
// charged amounts.
func TestRunDue_leaves_purchases_as_they_were(t *testing.T) {
	f := runCharged(t, nil, nil)
	require.Len(t, f.shop.purchases, 1)
	p := f.shop.purchases[0].Lines[0]
	assert.Equal(t, appmb.Line{Description: "Ads", QuantityMilli: 1000, UnitPriceMinor: 10000, UnitPriceE4: 1000000,
		VATCodeID: str("purchase_high"), LedgerAccountID: str("acc-4700")}, p)
}
