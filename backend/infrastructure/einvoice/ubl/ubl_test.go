package ubl_test

import (
	"encoding/xml"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/einvoice/ubl"
)

var update = flag.Bool("update", false, "rewrite the golden files")

var (
	issued = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	due    = issued.AddDate(0, 0, 14)
	high   = "vat-high"
	low    = "vat-low"
	rev    = "vat-rev"
)

func codes() []vat.Code {
	return []vat.Code{
		{ID: high, Key: "sales_high", Kind: vat.Sales, RateBasisPoints: 2100},
		{ID: low, Key: "sales_low", Kind: vat.Sales, RateBasisPoints: 900},
		{ID: rev, Key: "sales_reverse", Kind: vat.Sales, RateBasisPoints: 0},
	}
}

func seller() settings.CompanyProfile {
	return settings.CompanyProfile{LegalName: "Example Shop B.V.", TradingName: "Example Shop", VATNumber: "NL123456782B01", ChamberOfCommerce: "12345678",
		Email: "shop@example.com", IBAN: "NL91 ABNA 0417 1643 00", BIC: "ABNANL2A",
		Address: settings.CompanyAddress{Street: "Hoofdstraat", HouseNumber: "1", PostalCode: "1234 AB", City: "Utrecht", Country: "NL"}}
}

func invoice() invoices.Invoice {
	return invoices.Invoice{Number: "2026-0001", Status: invoices.Issued, Currency: "EUR", Language: "nl", Reference: "PO-7",
		IssueDate: &issued, DueDate: &due, PaymentTermDays: 14,
		BillTo: invoices.BillTo{Name: "Beispiel GmbH", Attention: "Jan Voorbeeld", Address1: "Marktplatz 2", Postcode: "10115", City: "Berlin", Country: "DE",
			Email: "billing@example.com", VATNumber: "DE123456789"},
		Lines: []invoices.Line{
			{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: &high, VATRateBasisPoints: 2100},
			{Description: "Cups", QuantityMilli: 1500, UnitPriceMinor: 333, VATCodeID: &low, VATRateBasisPoints: 900},
		}}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, strings.ReplaceAll(string(want), "\r\n", "\n"), string(got))
}

// parsed is the parts of a UBL file the tests add up.
type parsed struct {
	XMLName  xml.Name
	ID       string `xml:"ID"`
	TaxTotal struct {
		Amount    string `xml:"TaxAmount"`
		Subtotals []struct {
			Taxable  string `xml:"TaxableAmount"`
			Tax      string `xml:"TaxAmount"`
			Category string `xml:"TaxCategory>ID"`
		} `xml:"TaxSubtotal"`
	} `xml:"TaxTotal"`
	Totals struct {
		LineExtension string `xml:"LineExtensionAmount"`
		TaxExclusive  string `xml:"TaxExclusiveAmount"`
		TaxInclusive  string `xml:"TaxInclusiveAmount"`
		Payable       string `xml:"PayableAmount"`
	} `xml:"LegalMonetaryTotal"`
	Lines []struct {
		Amount   string `xml:"LineExtensionAmount"`
		Invoiced string `xml:"InvoicedQuantity"`
		Credited string `xml:"CreditedQuantity"`
		Price    string `xml:"Price>PriceAmount"`
		Base     string `xml:"Price>BaseQuantity"`
	} `xml:",any"`
}

func cents(t *testing.T, s string) int64 {
	t.Helper()
	f, err := strconv.ParseFloat(s, 64)
	require.NoError(t, err, s)
	if f < 0 {
		return int64(f*100 - 0.5)
	}
	return int64(f*100 + 0.5)
}

// consistent checks the sums EN 16931 asks for: lines add up to the line
// total, categories to the tax total, quantity × price to each line.
func consistent(t *testing.T, data []byte) parsed {
	t.Helper()
	var p parsed
	require.NoError(t, xml.Unmarshal(data, &p))
	var lines, taxable, tax int64
	for _, l := range p.Lines {
		if l.Amount == "" {
			continue
		}
		lines += cents(t, l.Amount)
		qty := l.Invoiced + l.Credited
		q, _ := strconv.ParseFloat(qty, 64)
		base := 1.0
		if l.Base != "" {
			base, _ = strconv.ParseFloat(l.Base, 64)
		}
		price, _ := strconv.ParseFloat(l.Price, 64)
		assert.InDelta(t, float64(cents(t, l.Amount))/100, q*price/base, 0.005, "quantity × price is the line's amount")
	}
	for _, s := range p.TaxTotal.Subtotals {
		taxable += cents(t, s.Taxable)
		tax += cents(t, s.Tax)
	}
	assert.Equal(t, lines, cents(t, p.Totals.LineExtension))
	assert.Equal(t, lines, taxable)
	assert.Equal(t, tax, cents(t, p.TaxTotal.Amount))
	assert.Equal(t, lines+tax, cents(t, p.Totals.TaxInclusive))
	assert.Equal(t, p.Totals.TaxInclusive, p.Totals.Payable)
	return p
}

func TestWrite_Invoice(t *testing.T) {
	got, err := ubl.Write(ubl.Input{Invoice: invoice(), Seller: seller(), Codes: codes(), PDF: &ubl.File{Name: "factuur-2026-0001.pdf", Data: []byte("%PDF-1.4")}})

	require.NoError(t, err)
	golden(t, "invoice.xml", got)
	p := consistent(t, got)
	assert.Equal(t, "Invoice", p.XMLName.Local)
	assert.Equal(t, "30.00", p.Totals.TaxExclusive)
	assert.Equal(t, "5.70", p.TaxTotal.Amount)
	assert.Contains(t, string(got), "<cbc:PaymentID>RF3120260001</cbc:PaymentID>")
	assert.Contains(t, string(got), `<cbc:EmbeddedDocumentBinaryObject mimeCode="application/pdf" filename="factuur-2026-0001.pdf">JVBERi0xLjQ=</cbc:EmbeddedDocumentBinaryObject>`)
}

func TestWrite_PricesWithVATAddUp(t *testing.T) {
	inv := invoice()
	inv.PricesIncludeTax = true
	inv.Lines = []invoices.Line{
		{Description: "A", QuantityMilli: 3000, UnitPriceMinor: 333, VATCodeID: &high, VATRateBasisPoints: 2100},
		{Description: "B", QuantityMilli: 1000, UnitPriceMinor: 199, VATCodeID: &high, VATRateBasisPoints: 2100},
		{Description: "C", QuantityMilli: 7000, UnitPriceMinor: 101, VATCodeID: &low, VATRateBasisPoints: 900},
	}

	got, err := ubl.Write(ubl.Input{Invoice: inv, Seller: seller(), Codes: codes()})

	require.NoError(t, err)
	p := consistent(t, got)
	assert.Equal(t, inv.Totals().Gross, cents(t, p.Totals.Payable), "the same total as the invoice")
	assert.Equal(t, inv.Totals().VAT, cents(t, p.TaxTotal.Amount))
}

func TestWrite_ReverseCharge(t *testing.T) {
	inv := invoice()
	inv.Lines = []invoices.Line{{Description: "Consulting", QuantityMilli: 1000, UnitPriceMinor: 50000, VATCodeID: &rev}}

	got, err := ubl.Write(ubl.Input{Invoice: inv, Seller: seller(), Codes: codes()})

	require.NoError(t, err)
	p := consistent(t, got)
	assert.Equal(t, "AE", p.TaxTotal.Subtotals[0].Category)
	assert.Contains(t, string(got), "<cbc:TaxExemptionReasonCode>VATEX-EU-AE</cbc:TaxExemptionReasonCode>")
}

func TestWrite_CreditNote(t *testing.T) {
	orig := invoice()
	note, err := orig.CreditNote()
	require.NoError(t, err)
	note.Status, note.Number, note.IssueDate = invoices.Issued, "2026-0002", &issued

	got, err := ubl.Write(ubl.Input{Invoice: note, Seller: seller(), Codes: codes()})

	require.NoError(t, err)
	golden(t, "credit-note.xml", got)
	p := consistent(t, got)
	assert.Equal(t, "CreditNote", p.XMLName.Local)
	assert.Equal(t, "30.00", p.Totals.TaxExclusive, "a credit note states positive amounts")
	assert.Contains(t, string(got), "<cbc:ID>2026-0001</cbc:ID>", "it names the invoice it credits")
	assert.NotContains(t, string(got), "PaymentMeans")
}

func TestWrite_OnlyIssued(t *testing.T) {
	inv := invoice()
	inv.Status, inv.Number = invoices.Draft, ""
	_, err := ubl.Write(ubl.Input{Invoice: inv, Seller: seller()})
	assert.ErrorIs(t, err, ubl.ErrNotIssued)
}

func TestFilename(t *testing.T) {
	assert.Equal(t, "invoice-2026-0001.xml", ubl.Filename(invoices.Invoice{Number: "2026-0001"}))
	assert.Equal(t, "invoice-A-1.xml", ubl.Filename(invoices.Invoice{Number: "A/1"}))
}

// An invoice copied from an order states each line's net and the VAT as
// charged: the same total as the invoice and the order (issue #116).
func TestWrite_CopiedLinesStateTheirAmountsAsCharged(t *testing.T) {
	inv := invoice()
	inv.Lines = nil
	for _, a := range [][3]int64{{1, 1008, 91}, {5, 913, 82}, {1, 450, 40}, {2, 732, 66}, {1, 733, 66}} {
		l := invoices.Line{Description: "Item", QuantityMilli: a[0] * 1000, VATCodeID: &low, VATRateBasisPoints: 900}
		l.SetCopied(a[1], a[2], false)
		inv.Lines = append(inv.Lines, l)
	}
	inv.Lines = append(inv.Lines, invoices.Line{Description: "Typed", QuantityMilli: 1000, UnitPriceMinor: 333, VATCodeID: &low, VATRateBasisPoints: 900})

	got, err := ubl.Write(ubl.Input{Invoice: inv, Seller: seller(), Codes: codes()})

	require.NoError(t, err)
	p := consistent(t, got)
	assert.Equal(t, inv.Totals().Gross, cents(t, p.Totals.Payable))
	assert.Equal(t, int64(91+82+40+66+66+30), cents(t, p.TaxTotal.Amount), "copied VAT as charged, the typed line's worked out")
	assert.Contains(t, string(got), "<cbc:InvoicedQuantity unitCode=\"C62\">5</cbc:InvoicedQuantity>\n    <cbc:LineExtensionAmount currencyID=\"EUR\">9.13</cbc:LineExtensionAmount>")

	inv.PricesIncludeTax = true
	got, err = ubl.Write(ubl.Input{Invoice: inv, Seller: seller(), Codes: codes()})
	require.NoError(t, err)
	p = consistent(t, got)
	assert.Equal(t, inv.Totals().Gross, cents(t, p.Totals.Payable))
	assert.Contains(t, string(got), `<cbc:LineExtensionAmount currencyID="EUR">9.13</cbc:LineExtensionAmount>`, "a copied line keeps its net")
}
