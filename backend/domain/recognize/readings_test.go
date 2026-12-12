package recognize

import (
	"testing"
	"time"
)

func TestReadReadings_PicksTheReadingTheRulesUnderstandBest(t *testing.T) {
	today := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	garbled := "~~ %% ^^\nxx\n"
	good := "Voorbeeld Leverancier B.V.\nFactuurnummer: F-2026-17\nFactuurdatum: 12-05-2026\n\nSubtotaal 100,00\nBTW 21% 21,00\nTotaal 121,00\n"

	got := ReadReadings([]string{garbled, good}, today, Self{})

	if !got.TotalInclTax.Found || got.TotalInclTax.V != 12100 {
		t.Fatalf("total = %+v, want 121,00 from the readable reading", got.TotalInclTax)
	}
	if got.Reference.V != "F-2026-17" {
		t.Errorf("reference = %q", got.Reference.V)
	}
}

func TestReadReadings_NoReadingsIsAnEmptyExtraction(t *testing.T) {
	got := ReadReadings(nil, time.Now(), Self{})
	if got.TotalInclTax.Found || got.Date.Found {
		t.Fatalf("got %+v, want nothing found", got)
	}
}

func TestReadReadings_OneReadingIsParsedAsItIs(t *testing.T) {
	today := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	text := "Factuurdatum: 12-05-2026\nTotaal 121,00\n"
	if got, want := ReadReadings([]string{text}, today, Self{}), ParseTextFor(text, today, Self{}); got.TotalInclTax != want.TotalInclTax || got.Date != want.Date {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestReadReadings_GivesTheTextItTook(t *testing.T) {
	garbled, good := "~~ %% ^^\nxx\n", "Voorbeeld B.V.\nTotaal 121,00\n12-05-2026\n"
	if got := ReadReadings([]string{garbled, good}, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Self{}).Text; got != good {
		t.Errorf("text = %q, want the readable reading", got)
	}
}

func TestReadReadings_TellsAnUnbackedName(t *testing.T) {
	const rest = "TOTAAL 36,30\nDatum 20/10/2026\n"
	for name, tc := range map[string]struct {
		readings []string
		want     bool
	}{
		"another reading has another name": {[]string{"DICKO\n" + rest, "paar rk Fat\n" + rest}, true},
		"two readings agree":               {[]string{"EXAMPLE SHOP\n" + rest, "EXAMPLE SHOP\n" + rest}, false},
		"a legal form":                     {[]string{"Example Shop B.V.\n" + rest, "paar rk Fat\n" + rest}, false},
		"the website":                      {[]string{"VOORBEELD\nwww.voorbeeld.nl\n" + rest, "paar rk Fat\n" + rest}, false},
		"one reading":                      {[]string{"EXAMPLE SHOP\n" + rest}, false},
	} {
		if got := ReadReadings(tc.readings, today, Self{}); got.NameUnbacked != tc.want {
			t.Errorf("%s: name %q unbacked = %v, want %v", name, got.Supplier.Name, got.NameUnbacked, tc.want)
		}
	}
}

// Two readings of a till receipt the rules make as much of: the one whose
// lines add up as printed is taken, not the one that came first.
func TestReadReadings_PrefersTheReadingWhoseLinesAddUp(t *testing.T) {
	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const head = "Kassabon\nAant Omschrijving P.st/kg Bedrag\n"
	misread := head + "é SPARKLING WATER 6X\nVan 6,48 voor 5,50 33,00\n[o Statiegeld 1,50 9,00\n4 MINERAL WATER BL. 4,06 16,00\nTotaal 58,00\n"
	clean := head + "6 SPARKLING WATER 6X\nVan 6,48 voor 5,50 33.00\n6 Statiegeld 1.50 9.00\n4 MINERAL WATER BL. 4.00 16,00\nTotaal 58,00\n"

	got := ReadReadings([]string{misread, clean}, today, Self{})

	if got.Text != clean {
		t.Fatalf("took the reading %q, want the one whose lines add up", got.Text)
	}
	for _, l := range got.Lines {
		if l.Quantity.Confidence != Certain || l.Price.Confidence != Certain {
			t.Errorf("line %q: quantity %v, price %v, want both certain", l.Description, l.Quantity.Confidence, l.Price.Confidence)
		}
	}
}
