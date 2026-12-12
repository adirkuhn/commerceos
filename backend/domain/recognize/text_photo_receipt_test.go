package recognize

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// The photo receipt fixtures are a synthetic till receipt of a shop whose
// name is in its logo only, as four OCR modes read one photo of it: each
// makes another name of the logo or the column header, and the cleanest
// one lost the new price of a promotion note ("Van 6,48 voor"), a quantity
// (9 for 6), the deposit's quantity, a digit of a price ("S.00") and the
// amount the VAT is worked out over.
func photoReceipt(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, mode := range []string{"psm3", "psm4", "rapidocr", "psm6"} {
		data, err := os.ReadFile(filepath.Join("testdata", "nl_photo_receipt_"+mode+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(data))
	}
	return out
}

func TestReadReadingsOfAPhotoReceipt(t *testing.T) {
	got := ReadReadings(photoReceipt(t), today, Self{})

	checkText(t, got, textWant{
		kind: KindReceipt, vat: "NL001234560B01", zip: "1234 AB", city: "Amsterdam", country: "NL",
		date: "2026-10-22", incl: "62.94", vat21: []string{"9:49.49:4.45", "0:9.00:0.00"}, prices: "incl",
		lines: []string{"MINERAL WATER 1L..|6|3.99|23.94|9", "SPARKLING WATER 6X|6|5.00|30.00|9", "Statiegeld|6|1.50|9.00|0"},
		good:  true,
	})
	if got.Supplier.Name != "" {
		t.Errorf("supplier name = %q, want none: every reading makes something else of the logo", got.Supplier.Name)
	}
}

func lineStrings(lines []Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Description+"|"+l.Quantity.V+"|"+amountString(l.Price.Found, l.Price.V)+"|"+amountString(l.Total.Found, l.Total.V))
	}
	return out
}

func TestReceiptLinesWithOCRDamage(t *testing.T) {
	const header = "Aant Omschrijving P.st/kg Bedrag\n"
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"a promotion note without its new price is no item": {
			header + "6 SPARKLING WATER 6X 5,00 30,00\nVan 6,48 voor\nTotaal 30,00\n", []string{"SPARKLING WATER 6X|6|5.00|30.00"},
		},
		"an item whose name starts like a note stays": {
			header + "1 VAN HOUTEN CACAO 4,00 4,00\nTotaal 4,00\n", []string{"VAN HOUTEN CACAO|1|4.00|4.00"},
		},
		"a quantity that is not printed follows from the amounts": {
			"Statiegeld 1,50 9,00\nTotaal 9,00\n", []string{"Statiegeld|6|1.50|9.00"},
		},
		"a quantity read wrong follows from the amounts": {
			header + "9 SPARKLING WATER 6X 5,00 30,00\nTotaal 30,00\n", []string{"SPARKLING WATER 6X|6|5.00|30.00"},
		},
		"without a quantity column first, a leading number is part of the name": {
			"7 UP BLIK 1,00 2,00\nTotaal 2,00\n", []string{"7 UP BLIK|2|1.00|2.00"},
		},
		"S for 5 in a price": {
			header + "6 SPARKLING WATER S.00 30,00\nTotaal 30,00\n", []string{"SPARKLING WATER|6|5.00|30.00"},
		},
		"what is left of the unit price is not part of the name": {
			header + "6 MINERAL WATER 3 9 23,94\nTotaal 23,94\n", []string{"MINERAL WATER|6|3.99|23.94"},
		},
		"a quantity read as a letter follows from the price note under it": {
			header + "é SPARKLING WATER 6X\nVan 6,48 voor 5,50 33,00\nTotaal 33,00\n", []string{"SPARKLING WATER 6X|6|5.50|33.00"},
		},
		"what OCR made of the quantity is not part of the name": {
			header + "[o Statiegeld 1,50 9,00\nTotaal 9,00\n", []string{"Statiegeld|6|1.50|9.00"},
		},
		"with a quantity column, the first number stays the quantity when the price is misread": {
			header + "4 MINERAL WATER BL. 4,06 16,00\nTotaal 16,00\n", []string{"MINERAL WATER BL.|4|4.00|16.00"},
		},
		"without a quantity column, a short word before the name stays": {
			"XL SHIRT 5,00 10,00\nTotaal 10,00\n", []string{"XL SHIRT|2|5.00|10.00"},
		},
		"numbers that are no unit price stay in the name": {
			header + "6 BATTERIJ 4 2 23,94\nTotaal 23,94\n", []string{"BATTERIJ 4 2|6|3.99|23.94"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, lineStrings(ParseText(tc.text, today).Lines)); diff != "" {
				t.Errorf("lines (-want +got)\n%s", diff)
			}
		})
	}
}

// With the amount the VAT is over unreadable, the deposits among the lines
// tell what it is: they have no VAT.
func TestTaxableAmountLeavesOutDeposits(t *testing.T) {
	got := ParseText("1 COLA 10,90 10,90\n1 Statiegeld 2,00 2,00\nTotaal 12,90\nBTW 9% 0,90\n", today)
	if diff := cmp.Diff([]VAT{{Rate: "9", Taxable: 1000, Tax: 90}, {Rate: "0", Taxable: 200}}, got.VAT); diff != "" {
		t.Errorf("VAT (-want +got)\n%s", diff)
	}
}

func TestVATAddsUp(t *testing.T) {
	for _, tc := range []struct {
		v    VAT
		want bool
	}{
		{VAT{Rate: "9", Taxable: 4949, Tax: 445}, true},
		{VAT{Rate: "9", Taxable: 5849, Tax: 445}, false},
		{VAT{Rate: "0", Taxable: 900}, true},
		{VAT{Rate: "21", Taxable: 10000, ReverseCharge: true}, true},
		{VAT{Rate: "", Taxable: 10000}, false},
	} {
		if got := tc.v.AddsUp(); got != tc.want {
			t.Errorf("%+v adds up: %v, want %v", tc.v, got, tc.want)
		}
	}
}

// "Ag" at the end of OCR noise is a word, "AG" after a name a legal form.
func TestShortLegalFormsAreCapitals(t *testing.T) {
	for in, want := range map[string]bool{
		"Beispiel AG": true, "Exemple SA": true, "Example Shop B.V.": true, "Example Shop bv": true, "Beispiel GmbH": true,
		"RE po, t/hey Bed i Ag": false, "Fat ab": false, "Example Shop": false,
	} {
		if got := hasLegalForm(in); got != want {
			t.Errorf("hasLegalForm(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSupplierNameNoReadingsAgreeOn(t *testing.T) {
	const vat = "BTW NL123456782B01\nTOTAAL 36,30\nDatum 20/10/2026\n"
	for name, tc := range map[string]struct {
		readings []string
		want     string
	}{
		"three readings, three names": {
			[]string{"DICKO\n" + vat, "paar rk Fat\n" + vat, "DOL CK\n" + vat}, "",
		},
		"two of three agree": {
			[]string{"paar rk Fat\n" + vat, "EXAMPLE SHOP\n" + vat, "EXAMPLE SHOP\n" + vat}, "EXAMPLE SHOP",
		},
		"a legal form backs a name": {
			[]string{"Example Shop B.V.\n" + vat, "paar rk Fat\n" + vat, "DOL CK\n" + vat}, "Example Shop B.V.",
		},
		"the website backs a name": {
			[]string{"VOORBEELD\nwww.voorbeeld.nl\n" + vat, "paar rk Fat\n" + vat, "DOL CK\n" + vat}, "VOORBEELD",
		},
		"two readings are too few to tell": {
			[]string{"EXAMPLE SHOP\n" + vat, "paar rk Fat\n" + vat}, "EXAMPLE SHOP",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ReadReadings(tc.readings, today, Self{}).Supplier.Name; got != tc.want {
				t.Errorf("name = %q, want %q", got, tc.want)
			}
		})
	}
}

// OCR may garble the header that says the quantity comes first. Lines whose
// first number times the price makes the total say so too.
func TestText_AMisreadQuantityWithoutAHeader(t *testing.T) {
	for name, tc := range map[string]struct{ text, want string }{
		"other lines start with their quantity": {"Aant Onschrijving P.st/kg EUR Bedrag EUR\n6 MINERAL WATER 1L 3 9 23,94\n9 SPARKLING WATER 6X 5,00 30,00\nTotaal 53,94\n", "SPARKLING WATER 6X"},
		"nothing says what the number is":       {"COLA 1,50 3,00\n9 SPARKLING WATER 6X 5,00 30,00\nTotaal 33,00\n", "9 SPARKLING WATER 6X"},
	} {
		got := ParseText(tc.text, today)
		if len(got.Lines) != 2 {
			t.Fatalf("%s: lines = %v", name, lineStrings(got.Lines))
		}
		if l := got.Lines[1]; l.Description != tc.want || l.Quantity.V != "6" || l.Quantity.Confidence != Uncertain {
			t.Errorf("%s: line = %q, quantity %v", name, l.Description, l.Quantity)
		}
	}
}
