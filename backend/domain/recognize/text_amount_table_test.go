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
