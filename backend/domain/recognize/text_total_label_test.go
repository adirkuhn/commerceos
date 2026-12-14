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
	// The VAT summary is torn apart: "9% × 43,45" lost its tax. A rate
	// whose tax does not fit its taxable amount is no reading of it.
	for _, v := range got.VAT {
		if v.Taxable != 0 && !taxFits(v.Taxable, v.Tax, v.Rate) {
			t.Errorf("VAT %s%% of %s = %s does not add up", v.Rate, amountString(true, v.Taxable), amountString(true, v.Tax))
		}
	}
}
