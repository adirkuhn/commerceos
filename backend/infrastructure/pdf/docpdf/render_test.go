package docpdf_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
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
		Lines:     []documents.Line{{Description: "Feijão preto — 1 kg", QuantityMilli: 2000, UnitPriceMinor: 1250, VATRateBasisPoints: 2100, AmountMinor: 2500}},
		Net:       2500, VAT: 525, Gross: 3025, ByRate: []documents.RateTotal{{RateBasisPoints: 2100, Net: 2500, VAT: 525}},
		Notes: "Bedankt voor je bestelling",
	}
}

func layout(style layouts.Style) layouts.Layout {
	return layouts.Layout{Name: "x", Style: style, AccentColor: "#0f766e", Font: layouts.FontSans, LogoSide: layouts.Right, AddressSide: layouts.Left, Footer: "Leveringsvoorwaarden op example.com"}
}

func TestRender_everyStyleFontAndLanguage(t *testing.T) {
	for _, style := range []layouts.Style{layouts.StyleClassic, layouts.StyleModern, layouts.StyleCompact} {
		for _, font := range []layouts.Font{layouts.FontSans, layouts.FontSerif} {
			for _, lang := range documents.Languages {
				t.Run(fmt.Sprintf("%s/%s/%s", style, font, lang), func(t *testing.T) {
					l := layout(style)
					l.Font = font
					l.AddressSide, l.LogoSide = layouts.Right, layouts.Left
					pdf, err := docpdf.Render(invoice(lang), l)
					require.NoError(t, err)
					assert.True(t, bytes.HasPrefix(pdf, []byte("%PDF-")))
				})
			}
		}
	}
}

// The fonts travel inside the PDF, so no viewer swaps in its own letters
// (that is what spread "Jan" into "J an").
func TestRender_embedsItsFonts(t *testing.T) {
	pdf, err := docpdf.Render(invoice("nl"), layout(layouts.StyleClassic), docpdf.Uncompressed())
	require.NoError(t, err)

	assert.Contains(t, string(pdf), "/FontFile2")
	assert.NotContains(t, string(pdf), "/BaseFont /Helvetica")
	assert.NotContains(t, string(pdf), "/BaseFont /Times")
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
}

func TestRender_manyPages(t *testing.T) {
	d := invoice("en")
	for i := 0; i < 80; i++ {
		d.Lines = append(d.Lines, documents.Line{Description: fmt.Sprintf("Item %d", i), QuantityMilli: 1000, UnitPriceMinor: 100, VATRateBasisPoints: 900, AmountMinor: 100})
	}

	pdf, err := docpdf.Render(d, layout(layouts.StyleClassic), docpdf.Uncompressed())
	require.NoError(t, err)
	m := regexp.MustCompile(`/Count (\d+)`).FindSubmatch(pdf)
	require.NotNil(t, m)
	assert.Greater(t, string(m[1]), "1", "the lines run over more than one page")
}

func TestRender_paymentQR(t *testing.T) {
	l := layout(layouts.StyleClassic)
	l.ShowPaymentQR = true

	pdf, err := docpdf.Render(invoice("nl"), l, docpdf.Uncompressed())
	require.NoError(t, err)
	assert.Contains(t, string(pdf), "/Subtype /Image", "the code is drawn as an image")

	png, err := docpdf.RenderPNG(invoice("nl"), l)
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(png, []byte("\x89PNG")))
}
