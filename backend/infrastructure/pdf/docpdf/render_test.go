package docpdf_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/infrastructure/pdf/docpdf"
)

var day = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)

func invoice(lang string) documents.Document {
	due := day.AddDate(0, 0, 14)
	return documents.Document{
		Kind: documents.KindInvoice, Language: lang, Number: "2026-0001", Date: &day, DueDate: &due, Reference: "PO-7", Payable: true,
		Sender: documents.Sender{Party: documents.Party{Name: "Example Shop", Lines: []string{"Hoofdstraat 1", "1234 AB Utrecht"}, VATNumber: "NL123456782B01"},
			LegalName: "Example Shop B.V.", ChamberOfCommerce: "12345678", IBAN: "NL91ABNA0417164300", Email: "shop@example.com"},
		Recipient: documents.Party{Name: "Beispiel GmbH", Lines: []string{"Jan Voorbeeld", "Marktplatz 2", "10115 Berlin"}},
		Currency:  "EUR",
		Lines:     []documents.Line{{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATRateBasisPoints: 2100, AmountMinor: 2500}},
		Net:       2500, VAT: 525, Gross: 3025, ByRate: []documents.RateTotal{{RateBasisPoints: 2100, Net: 2500, VAT: 525}},
		Notes: "Bedankt voor je bestelling",
	}
}

func layout(style layouts.Style) layouts.Layout {
	return layouts.Layout{Name: "x", Style: style, AccentColor: "#0f766e", Font: layouts.FontSans, LogoSide: layouts.Right, AddressSide: layouts.Left, Footer: "Leveringsvoorwaarden op example.com"}
}

// text is what the uncompressed PDF shows, roughly: the strings drawn.
func text(t *testing.T, pdf []byte) string {
	t.Helper()
	require.True(t, bytes.HasPrefix(pdf, []byte("%PDF-")))
	var out bytes.Buffer
	for _, m := range regexp.MustCompile(`\(((?:\\.|[^\\)])*)\)\s*Tj`).FindAllSubmatch(pdf, -1) {
		out.Write(m[1])
		out.WriteByte('\n')
	}
	return out.String()
}

func TestRender_invoiceInDutch(t *testing.T) {
	pdf, err := docpdf.Render(invoice("nl"), layout(layouts.StyleClassic), docpdf.Uncompressed())
	require.NoError(t, err)
	got := text(t, pdf)

	for _, want := range []string{"Factuur", "Example Shop", "Beispiel GmbH", "Jan Voorbeeld", "2026-0001", "27-11-2026", "11-12-2026", "Vervaldatum",
		"Omschrijving", "Coffee beans", "Btw 21% over \x80 25,00", "\x80 30,25", "Bedankt voor je bestelling",
		"Graag \x80 30,25 betalen voor 11-12-2026 op NL91ABNA0417164300 \\(Example Shop B.V.\\), onder vermelding van",
		"KvK 12345678", "Leveringsvoorwaarden op example.com", "Pagina 1 van"} {
		assert.Contains(t, got, want)
	}
	assert.NotContains(t, got, "CONCEPT")
}

func TestRender_everyStyleAndLanguage(t *testing.T) {
	for _, style := range []layouts.Style{layouts.StyleClassic, layouts.StyleModern, layouts.StyleCompact} {
		for _, lang := range documents.Languages {
			t.Run(fmt.Sprintf("%s/%s", style, lang), func(t *testing.T) {
				l := layout(style)
				l.Font = layouts.FontSerif
				l.AddressSide, l.LogoSide = layouts.Right, layouts.Left
				pdf, err := docpdf.Render(invoice(lang), l)
				require.NoError(t, err)
				assert.True(t, bytes.HasPrefix(pdf, []byte("%PDF-")))
			})
		}
	}
}

func TestRender_draftQuoteInPortuguese(t *testing.T) {
	d := invoice("pt-BR")
	until := day.AddDate(0, 0, 14)
	d.Kind, d.Number, d.Draft, d.Payable, d.ValidUntil, d.DueDate = documents.KindQuote, "", true, false, &until, nil

	pdf, err := docpdf.Render(d, layout(layouts.StyleModern), docpdf.Uncompressed())
	require.NoError(t, err)
	got := text(t, pdf)

	assert.Contains(t, got, "Or\xe7amento")
	assert.Contains(t, got, "RASCUNHO")
	assert.Contains(t, got, "Este or\xe7amento \xe9 v\xe1lido at\xe9 11-12-2026.")
	assert.NotContains(t, got, "Por favor, pague", "a quote asks for no payment")
}

func TestRender_manyLinesTurnThePage(t *testing.T) {
	d := invoice("en")
	for i := 0; i < 80; i++ {
		d.Lines = append(d.Lines, documents.Line{Description: fmt.Sprintf("Item %d with a description long enough to wrap onto a second line in the table", i),
			QuantityMilli: 1000, UnitPriceMinor: 100, VATRateBasisPoints: 900, AmountMinor: 100})
	}

	pdf, err := docpdf.Render(d, layout(layouts.StyleCompact), docpdf.Uncompressed())
	require.NoError(t, err)

	assert.Contains(t, text(t, pdf), "Page 3 of")
}

func TestRender_withALogo(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 120, 40))
	for x := 0; x < 120; x++ {
		for y := 0; y < 40; y++ {
			img.Set(x, y, color.RGBA{15, 118, 110, 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	l := layout(layouts.StyleClassic)
	l.Logo = &layouts.Logo{ContentType: "image/png", Data: buf.Bytes()}

	pdf, err := docpdf.Render(invoice("en"), l, docpdf.Uncompressed())
	require.NoError(t, err)
	assert.Contains(t, string(pdf), "/Subtype /Image")

	l.Logo.Data = []byte("not an image")
	_, err = docpdf.Render(invoice("en"), l)
	assert.NoError(t, err, "a broken logo is left out")

	if os.Getenv("DOCPDF_SAMPLE") != "" {
		require.NoError(t, os.WriteFile(os.Getenv("DOCPDF_SAMPLE"), pdf, 0o644))
	}
}

func TestRender_orderConfirmationWithShipping(t *testing.T) {
	d := invoice("nl")
	d.Kind, d.Payable, d.DueDate, d.Number = documents.KindOrder, false, nil, "CO-1001"
	d.Lines = append(d.Lines, documents.Line{Shipping: true, QuantityMilli: 1000, UnitPriceMinor: 495, VATRateBasisPoints: 2100, AmountMinor: 495})

	pdf, err := docpdf.Render(d, layout(layouts.StyleClassic), docpdf.Uncompressed())
	require.NoError(t, err)
	got := text(t, pdf)

	assert.Contains(t, got, "Orderbevestiging")
	assert.Contains(t, got, "Verzending")
	assert.NotContains(t, got, "Vervaldatum")
	assert.NotContains(t, got, "Graag", "an order confirmation asks for no payment")
}

func TestRender_accentedLongDescriptionsWrap(t *testing.T) {
	d := invoice("pt-BR")
	d.Lines = []documents.Line{{Description: "Feijão preto — 1 kg, colheita nova, embalagem econômica para restaurantes e lanchonetes da região",
		QuantityMilli: 1000, UnitPriceMinor: 100, VATRateBasisPoints: 900, AmountMinor: 100}}

	pdf, err := docpdf.Render(d, layout(layouts.StyleClassic), docpdf.Uncompressed())
	require.NoError(t, err)
	got := text(t, pdf)

	assert.Contains(t, got, "Feij\xe3o preto \x97 1 kg")
	assert.Contains(t, got, "lanchonetes", "the rest wraps onto the next line")
}
