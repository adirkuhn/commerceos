package recognize

import (
	"testing"
)

// Three Tesseract readings of a photo of a drinks shop's till receipt
// (synthetic shop; layout and damage as OCR made of it). Each mangles the
// "Totaal" label on its own line ("Totaa] 60", "Tota a", "Totaal To = ee"),
// but reads the line under it, the item count and the total, cleanly.
var itemCountTotalReadings = []string{
	`ALLE DRANKEN GOEDKOPER!
BTW Nummer NL001234560B01
Voorbeeldplein 3
1234 AB Voorbeeld
Kassabon
Aant Omschrijving P.st/kg Bedra
| EUR EUR
2 CACHACA BI 0,7 “4 se
1 RED BULL 2474 0.251 29:65 ie
1 Statiegeld 3,60 sjen
| HEINEKEN PILSENER 18) anne
1 Statiegeld ‚00 18,06
Totaa] 60
4 Artikelen 89,77
Pin
ee 89,77
CLIENT TIGRES ae
| PAYMENT Edag
| Total: é É JGTx
`,
	`ALLE DRANKEN GOEDKOPER!

BTW Nummer NL001234560B01

Voorbeeldplein 3
1234 AB Voorbeeld |

Kassabon
Aant Omschr living P. a Bedra
28 EUR EUR -
2 CACHACA 510-7 17,29 A
1! RED BULL 24/1 0. 25. 29,99 29,99
1 Statiegeld 3,60 8,60
| HEINEKEN PILSENER 18,00 18,00
1 Statiege ld 3 60 3 60
Tota a
4 Artikelen 89,77
Pin
PO Ors en a a na 89 5 77
| PAYMENT “XE das
| Total:
89
`,
	`ALLE DRANKEN GOEDKOPER!
BTW Nummer NL001234560B01

Voorbeeldplein 3
1234 AB Voorbeeld

Kassabon

Aant Omschr living

P. a Bedra
5 zn EUR EUR
CACHACA 51 O 7L “17,208 E
| RED BUL dl 24/1 0.25. OREN tide
ege gr
1 HEINEKEN p 3,60 3,60
: Statiege 1g ESENER ye 18,00
Totaal To = ee
4 Artikelen 89,77
Pin
PQ OI: epee: O E Ue 89 5 a7
| PAYMENT *XXB5 aa
`,
}

func TestReceiptTotalOnTheItemCountLine(t *testing.T) {
	got := ReadReadings(itemCountTotalReadings, today, Self{})

	if amountString(true, got.TotalInclTax.V) != "89.77" {
		t.Errorf("total = %v, want 89.77", got.TotalInclTax)
	}
	for _, l := range got.Lines {
		switch l.Description {
		case "Artikelen", "ee":
			t.Errorf("line %q is the total or the card slip, not an item: %q", l.Description, lineStrings(got.Lines))
		}
	}
}

func TestItemCountLine(t *testing.T) {
	for line, want := range map[string]bool{
		"4 Artikelen 89,77":             true,
		"12 artikelen   €  9,10":        true,
		"1 artikel 3,99":                true,
		"3 items 12.00":                 true,
		"Aantal artikelen: 4 12,00":     true,
		"2 CACHACA 51 0.7L 17,29 34,58": false,
		"Artikelen 89,77":               false,
		"1 Statiegeld 3,60 3,60":        false,
	} {
		if got := isItemCountLine(line); got != want {
			t.Errorf("isItemCountLine(%q) = %v, want %v", line, got, want)
		}
	}
}
