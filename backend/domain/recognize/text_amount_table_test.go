package recognize

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A rent invoice's item table has no quantity or price column: each row
// prints its amount excl. VAT, the VAT, the rate and the amount incl. VAT,
// under a heading of two lines. Its rows are the lines, not a VAT summary,
// and "Netto huur" is no total excl. VAT (#286).
func TestParseTextAmountTable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "nl_rent_invoice.txt"))
	if err != nil {
		t.Fatal(err)
	}
	got := ParseText(string(data), time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC))
	checkText(t, got, textWant{
		kind: KindPurchaseInvoice, ref: "TEST100000000001", date: "2026-12-23",
		incl: "1269.29", excl: "1049.00", vat21: []string{"21:1049.00:220.29"}, prices: "excl",
		lines: []string{
			"Netto huur|1|1000.00|1000.00|21",
			"24uur service CV|1|20.00|20.00|21",
			"Glasfonds|1|20.00|20.00|21",
			"Ontstoppen leidingen|1|6.00|6.00|21",
			"Verwijderen graffiti|1|3.00|3.00|21",
		},
		good: true,
	})
	if got.TotalExclTax.Confidence != Certain {
		t.Errorf("total excl. VAT is %v, want certain", got.TotalExclTax.Confidence)
	}
	if !got.PricesInclTax.Found || got.PricesInclTax.Confidence != Certain {
		t.Errorf("prices incl. VAT = %+v, want certain", got.PricesInclTax)
	}
}

// A row of an amount table is kept only when its amounts add up: excl. +
// VAT = incl., and the VAT is the rate of the amount excl.
func TestReadAmountTableChecksRows(t *testing.T) {
	lines := []string{
		"Omschrijving      Bedrag excl. BTW      BTW      BTW%      Bedrag incl. BTW",
		"Huur              €  100,00             € 21,00  21%       € 121,00",
		"Service           €  100,00             € 20,00  21%       € 120,00",
		"Schoonmaak        €   50,00             €  4,50   9%       €  54,50",
	}
	got, table := readAmountTable(lines)
	if len(got) != 2 || got[0].Description != "Huur" || got[1].Description != "Schoonmaak" {
		t.Fatalf("lines = %+v, want Huur and Schoonmaak", got)
	}
	if got[1].TaxRate.V != "9" || got[1].Total.V != 5000 {
		t.Errorf("Schoonmaak = %+v", got[1])
	}
	if !table[1] || !table[3] {
		t.Errorf("table = %v, want rows 1 and 3 marked", table)
	}
}

// A table with a quantity or price column is left to the readers of item
// tables: its amount excl. VAT is no unit price.
func TestReadAmountTableLeavesPricedTables(t *testing.T) {
	lines := []string{
		"Omschrijving      Aantal    Prijs     Bedrag excl. BTW      BTW      Bedrag incl. BTW",
		"Huur              2         50,00     100,00                21,00    121,00",
	}
	if got, _ := readAmountTable(lines); got != nil {
		t.Errorf("lines = %+v, want none", got)
	}
}
