package recognize

import "testing"

// The second line of an item table's heading ("ex. BTW … incl. BTW") opens
// no VAT summary: the rows under it are items.
func TestClassifyHeadingSecondLineOpensNoVATTable(t *testing.T) {
	lines := []string{
		"Omschrijving      Aantal      Bedrag      BTW%      Bedrag",
		"                              ex. BTW               incl. BTW",
		"Glasfonds         1           20,00       21%       4,20      24,20",
	}
	if k := classify(lines)[2]; k != lineOther {
		t.Errorf("item row is %v, want an item line", k)
	}
}

// A totals row that prints excl. VAT, VAT and incl. VAT, adding up, gives
// the total excl. VAT too.
func TestReadTotalsRowOfThree(t *testing.T) {
	lines := []string{"Totalen      € 1.049,00   € 220,29      € 1.269,29"}
	got := readTotals(lines, classify(lines))
	if len(got.excl) != 1 || got.excl[0].v != 104900 {
		t.Errorf("excl = %+v, want 1049.00", got.excl)
	}
	if c, ok := best(got.incl); !ok || c.v != 126929 {
		t.Errorf("incl = %+v, want 1269.29", got.incl)
	}
}

// Prices are excl. VAT when the item heading says so on its second line.
func TestHeaderPricesOnSecondLine(t *testing.T) {
	cases := map[string]struct {
		lines []string
		found bool
		incl  bool
	}{
		"excl below": {[]string{"Omschrijving      Bedrag", "                  excl. BTW"}, true, false},
		"incl below": {[]string{"Omschrijving      Bedrag", "                  incl. BTW"}, true, true},
		"both below": {[]string{"Omschrijving      Bedrag      Bedrag", "                  ex. BTW     incl. BTW"}, false, false},
		"on heading": {[]string{"Omschrijving      Prijs excl. BTW", "Glasfonds 20,00"}, true, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, ok := headerPrices(c.lines)
			if ok != c.found || ok && got != c.incl {
				t.Errorf("headerPrices = %v, %v; want %v, %v", got, ok, c.incl, c.found)
			}
		})
	}
}
