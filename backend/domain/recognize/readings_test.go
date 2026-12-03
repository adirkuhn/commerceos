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
