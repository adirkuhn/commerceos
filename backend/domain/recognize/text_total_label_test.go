package recognize

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// A till receipt that prints "Totaal" on a line of its own, with the item
// count and the amount on the next line, then the card slip. Synthetic
// shop; the layout is a drinks shop's receipt as OCR read it.
const totalOnItsOwnLine = `ALLE DRANKEN GOEDKOPER!
BTW Nummer NL001234560B01
Voorbeeldplein 3
1234 AB Voorbeeld
Kassabon
Aant Omschrijving P.st/kg Bedrag
EUR EUR
2 CACHACA 51 0.7L 17,29 34.58
1 RED BULL 24/1 0.25L 6662 29,99
1 Statiegeld 3.60 3,60
1 HEINEKEN PILSENER 18,00 18,00
1
Statiegeld 3.60 3,60
Totaal
4 Artikelen 89.77
Pin
POI: 12345678 89.77
CLIENT TICKET
Terminal:
Merchant: 12345678
DEBIT MASTERCARD
PAYMENT
WORLDLINE, 18:32
Contactless 68
× 27.51
(BTW 9% × 43.45
(BTW 21% Verk. Nr Datum
Een artikel ruilen of retour brengen.
`

func TestReceiptTotalLabelOnItsOwnLine(t *testing.T) {
	got := ParseText(totalOnItsOwnLine, today)

	if !got.TotalInclTax.Found || amountString(true, got.TotalInclTax.V) != "89.77" {
		t.Errorf("total = %v, want 89.77", got.TotalInclTax)
	}
	want := []string{
		"CACHACA 51 0.7L|2|17.29|34.58",
		"RED BULL 24/1 0.25L 6662|1|29.99|29.99",
		"Statiegeld|1|3.60|3.60",
		"HEINEKEN PILSENER|1|18.00|18.00",
		"Statiegeld|1|3.60|3.60",
	}
	if diff := cmp.Diff(want, lineStrings(got.Lines)); diff != "" {
		t.Errorf("lines (-want +got):\n%s", diff)
	}
	// The VAT summary is torn apart: "9% × 43,45" lost its tax.
	for _, v := range got.VAT {
		if !couldBeTax(v.Taxable, v.Tax) {
			t.Errorf("VAT %s%% of %s = %s does not add up", v.Rate, amountString(true, v.Taxable), amountString(true, v.Tax))
		}
	}
}

// A column header that ends in "Totaal" is no total label: the line under
// it is the first item.
func TestColumnHeaderEndingInTotalIsNoTotalLabel(t *testing.T) {
	const text = `Voorbeeld Print B.V.
Factuur 2026-0042
Factuurdatum 01-10-2026
Aantal                 Product                                         Totaal
1                      Roll-up banner small, Cassette: Basic           €           43,31
1                      iDEAL                                           €            0,00
Subtotaal exclusief BTW                                                €           43,31
BTW 21%                                                                €            9,10
Totaal                                                                 €           52,41
`
	got := ParseText(text, today)
	if amountString(true, got.TotalInclTax.V) != "52.41" {
		t.Errorf("total = %v, want 52.41", got.TotalInclTax)
	}
	if len(got.Lines) == 0 || got.Lines[0].Description != "Roll-up banner small, Cassette: Basic" {
		t.Errorf("lines = %q, want the banner first", lineStrings(got.Lines))
	}
}

// A VAT row whose tax is more than any VAT rate could give is a torn
// summary line; a row whose tax only fits another rate is still a reading.
func TestVATRowsThatCannotBeTax(t *testing.T) {
	for name, tc := range map[string]struct {
		taxable, tax Amount
		keep         bool
	}{
		"tax of 94% of its amount":   {4632, 4345, false},
		"tax as large as its amount": {457, 457, false},
		"tax of another rate":        {657, 138, true},
		"tax of mixed rates":         {43544, 4307, true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := couldBeTax(tc.taxable, tc.tax); got != tc.keep {
				t.Errorf("couldBeTax(%d, %d) = %v, want %v", tc.taxable, tc.tax, got, tc.keep)
			}
		})
	}
}

// A photo's top line that is only a column rule ("|") is no name, and
// reading it does not fail.
func TestTopLineOfOnlyARule(t *testing.T) {
	const text = "|\nVoorbeeld Winkel 12\nVoorbeeldplein 1\n|\n_ AANTAL OMSCHRIJVING PRIJS BEDRAG\n|\n1 MELK 1,09 1,09\nTOTAAL 1,09\n"
	got := ParseText(text, today)
	if amountString(true, got.TotalInclTax.V) != "1.09" {
		t.Errorf("total = %v, want 1.09", got.TotalInclTax)
	}
}
