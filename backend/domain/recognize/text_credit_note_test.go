package recognize

import (
	"os"
	"path/filepath"
	"testing"
)

// A supplier's credit note is read as one: kind credit note, amounts as
// printed (positive), the lines of its column table.
func TestParseText_CreditNotes(t *testing.T) {
	tests := map[string]textWant{
		// Lot and expiry columns left empty, a reference code running on
		// into the description, a description that wraps, the total to
		// pay on the line under its label.
		"pt_nota_credito.txt": {
			kind: KindCreditNote, name: "EXEMPLO DISTRIBUICAO, LDA", vat: "PT123456789", ref: "NC EX1/0012", date: "2026-11-20", currency: "EUR",
			incl: "215.70", excl: "215.70", vat21: []string{"0:215.70:0.00"}, prices: "excl",
			lines: []string{
				"JARRO DE BARRO EXEMPLO N. 3 8 LITROS COM 2 TAMPA CORTICA|1|42.00|42.00|0",
				"DOCE DE GOIABA EXEMPLO ZERO 24X230G|24|1.65|39.60|0",
				"ARROZ BRANCO EXEMPLO 6 X 5KG|18|7.45|134.10|0",
			},
			good: true,
		},
		"nl_creditnota.txt": {
			kind: KindCreditNote, name: "Example Shop B.V.", vat: "NL123456782B01", kvk: "12345678",
			iban: "NL91ABNA0417164300", ref: "CN-2026-007", date: "2026-11-13", incl: "24.95", excl: "20.62",
			vat21: []string{"21:20.62:4.33"}, prices: "excl", lines: []string{"Retour draadloze muis|1|20.62|20.62|21"},
			good: true,
		},
	}
	for file, w := range tests {
		t.Run(file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", file))
			if err != nil {
				t.Fatal(err)
			}
			got := ParseText(string(data), today)
			checkText(t, got, w)
			if got.Kind.Confidence != Certain {
				t.Errorf("kind %q is %s, want certain", got.Kind.V, got.Kind.Confidence)
			}
		})
	}
}

// A page counter under a reference's label is no reference.
func TestReadReference_NotAPageCounter(t *testing.T) {
	got := readReference([]string{"                Nota de Crédito", "                Folha Nº 1 de 1", "Data: 2026-11-20"})
	if got.Found {
		t.Errorf("reference = %q, want none", got.V)
	}
}

// A code printed under the reference heading and running on into the
// description is left out of it.
func TestColumnRow_ReferenceRunningIntoTheDescription(t *testing.T) {
	head := "Lote   Referência   Descrição          Quant.  Preço   Valor"
	h, ok := columnHeader(head)
	if !ok {
		t.Fatal("no header")
	}
	row := "       DESCOMERC ARROZ EXEMPLO 5KG       18    7,450 €   134,10 €"
	l, _, ok := columnRow(row, h)
	if !ok || l.Description != "ARROZ EXEMPLO 5KG" {
		t.Errorf("row = %+v, %v", l, ok)
	}
}
