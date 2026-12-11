package docpdf

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

var day = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)

func sample(lang string) documents.Document {
	due := day.AddDate(0, 0, 14)
	d := documents.Document{
		Kind: documents.KindInvoice, Language: lang, Number: "2026-0001", PaymentReference: "RF3120260001", Date: &day, DueDate: &due, Reference: "PO-7", Payable: true,
		Sender: documents.Sender{Party: documents.Party{Name: "Example Shop", Lines: []string{"Hoofdstraat 1", "1234 AB Utrecht"}, VATNumber: "NL123456782B01"},
			LegalName: "Example Shop B.V.", ChamberOfCommerce: "12345678", IBAN: "NL91ABNA0417164300", Email: "shop@example.com"},
		Recipient: documents.Party{Name: "Beispiel GmbH", Lines: []string{"Jan Voorbeeld", "Marktplatz 2", "10115 Berlin"}},
		Currency:  "EUR",
		Lines:     []documents.Line{{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATRateBasisPoints: 2100, AmountMinor: 2500}},
		Net:       2500, VAT: 525, Gross: 3025, ByRate: []documents.RateTotal{{RateBasisPoints: 2100, Net: 2500, VAT: 525}},
		Notes: "Bedankt voor je bestelling",
	}
	d.PaymentText = documents.FillPaymentText(d, workflows.StandardPaymentText(lang))
	return d
}

func style(s layouts.Style) layouts.Layout {
	return layouts.Layout{Name: "x", Style: s, AccentColor: "#0f766e", Font: layouts.FontSans, LogoSide: layouts.Left, AddressSide: layouts.Left, Footer: "Leveringsvoorwaarden op example.com"}
}

func composed(t *testing.T, d documents.Document, l layouts.Layout) [][]item {
	t.Helper()
	pages, err := compose(d, l)
	require.NoError(t, err)
	require.NotEmpty(t, pages)
	return pages
}

// find is the text item on the page that reads exactly s.
func find(t *testing.T, page []item, s string) item {
	t.Helper()
	for _, it := range page {
		if it.kind == textItem && it.text == s {
			return it
		}
	}
	require.Failf(t, "text not on the page", "%q", s)
	return item{}
}

func texts(pages [][]item) string {
	var b strings.Builder
	for _, page := range pages {
		for _, it := range page {
			if it.kind == textItem {
				b.WriteString(it.text)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func TestCompose_recipientSitsInTheEnvelopeWindow(t *testing.T) {
	l := style(layouts.StyleClassic)
	page := composed(t, sample("nl"), l)[0]

	name := find(t, page, "Beispiel GmbH")
	assert.Equal(t, margin, name.x, "a left window starts at the page margin")
	assert.InDelta(t, windowTop, name.y, 0.01)
	assert.Greater(t, find(t, page, "Jan Voorbeeld").y, name.y)

	l.AddressSide = layouts.Right
	page = composed(t, sample("nl"), l)[0]
	assert.Equal(t, rightWindowX, find(t, page, "Beispiel GmbH").x)
}

func TestCompose_senderBlockOppositeTheAddress(t *testing.T) {
	l := style(layouts.StyleClassic)
	page := composed(t, sample("nl"), l)[0]

	name := find(t, page, "Example Shop B.V.")
	assert.Equal(t, senderRightX, name.x)
	assert.Less(t, name.y, windowTop, "the sender block starts above the window")
	for _, s := range []string{"Hoofdstraat 1", "shop@example.com", "KvK 12345678", "Btw-nr. NL123456782B01", "IBAN NL91ABNA0417164300"} {
		it := find(t, page, s)
		assert.Equal(t, senderRightX, it.x, s)
		assert.Greater(t, it.y, name.y, s)
	}

	l.AddressSide = layouts.Right
	page = composed(t, sample("nl"), l)[0]
	assert.Equal(t, margin, find(t, page, "Example Shop B.V.").x)
}

func TestCompose_titleCarriesTheNumber(t *testing.T) {
	page := composed(t, sample("nl"), style(layouts.StyleClassic))[0]

	title := find(t, page, "Factuur 2026-0001")
	assert.True(t, title.bold)
	assert.Greater(t, title.size, 2*find(t, page, "Coffee beans").size-1)
	assert.Greater(t, title.y, find(t, page, "10115 Berlin").y, "the title comes under the address")
}

func TestCompose_factsInARowUnderAHeavyRule(t *testing.T) {
	page := composed(t, sample("nl"), style(layouts.StyleClassic))[0]

	title := find(t, page, "Factuur 2026-0001")
	labels := []item{find(t, page, "Factuurdatum"), find(t, page, "Vervaldatum"), find(t, page, "Uw referentie")}
	values := []item{find(t, page, "27-11-2026"), find(t, page, "11-12-2026"), find(t, page, "PO-7")}
	for i := range labels {
		assert.Equal(t, labels[0].y, labels[i].y, "the labels share one row")
		assert.Equal(t, labels[i].x, values[i].x, "each value stands under its label")
		assert.Greater(t, values[i].y, labels[i].y)
		if i > 0 {
			assert.Greater(t, labels[i].x, labels[i-1].x)
		}
	}
	var heavy bool
	for _, it := range page {
		if it.kind == ruleItem && it.lineW >= 0.6 && it.y > title.y && it.y < labels[0].y {
			heavy = true
		}
	}
	assert.True(t, heavy, "a heavy rule between the title and the facts")
}

func TestCompose_totalStandsOnATintedBand(t *testing.T) {
	page := composed(t, sample("nl"), style(layouts.StyleClassic))[0]

	total := find(t, page, "€ 30,25")
	assert.True(t, total.bold)
	var band bool
	for _, it := range page {
		if it.kind == fillItem && it.y <= total.y && it.y+it.h >= total.y+total.h && it.x <= total.x && it.x+it.w >= total.x+total.w {
			band = true
			assert.NotEqual(t, rgb{255, 255, 255}, it.color)
		}
	}
	assert.True(t, band)
}

func TestCompose_invoiceInDutch(t *testing.T) {
	// Paragraphs wrap, so the words are compared as one run of text.
	got := strings.Join(strings.Fields(texts(composed(t, sample("nl"), style(layouts.StyleClassic)))), " ")

	for _, want := range []string{"Factuur 2026-0001", "Example Shop B.V.", "Beispiel GmbH", "Jan Voorbeeld", "27-11-2026", "11-12-2026", "Vervaldatum",
		"Omschrijving", "Coffee beans", "Btw 21% over € 25,00", "€ 30,25", "Bedankt voor je bestelling",
		"Graag € 30,25 betalen voor 11-12-2026 op NL91ABNA0417164300 (Example Shop B.V.), onder vermelding van RF31 2026 0001.",
		"KvK 12345678", "Leveringsvoorwaarden op example.com", "Pagina 1 van 1"} {
		assert.Contains(t, got, want)
	}
	assert.NotContains(t, got, "CONCEPT")
}

func TestCompose_draftQuoteInPortuguese(t *testing.T) {
	d := sample("pt-BR")
	until := day.AddDate(0, 0, 14)
	d.Kind, d.Number, d.Draft, d.Payable, d.ValidUntil, d.DueDate = documents.KindQuote, "", true, false, &until, nil

	pages := composed(t, d, style(layouts.StyleModern))
	got := strings.Join(strings.Fields(texts(pages)), " ")

	find(t, pages[0], "Orçamento")
	assert.Contains(t, got, "RASCUNHO")
	assert.Contains(t, got, "Válido até")
	assert.Contains(t, got, "Este orçamento é válido até 11-12-2026.")
	assert.NotContains(t, got, "Por favor, pague", "a quote asks for no payment")
}

func TestCompose_modernHasAnAccentStrip(t *testing.T) {
	page := composed(t, sample("en"), style(layouts.StyleModern))[0]

	var strip bool
	for _, it := range page {
		if it.kind == fillItem && it.y == 0 && it.w == pageW && it.color == (rgb{15, 118, 110}) {
			strip = true
		}
	}
	assert.True(t, strip)
	assert.Equal(t, rgb{15, 118, 110}, find(t, page, "Invoice 2026-0001").color)
}

func TestCompose_manyLinesTurnThePageAndRepeatTheHeader(t *testing.T) {
	d := sample("en")
	for i := 0; i < 80; i++ {
		d.Lines = append(d.Lines, documents.Line{Description: fmt.Sprintf("Item %d with a description long enough to wrap onto a second line in the table", i),
			QuantityMilli: 1000, UnitPriceMinor: 100, VATRateBasisPoints: 900, AmountMinor: 100})
	}

	pages := composed(t, d, style(layouts.StyleCompact))

	require.GreaterOrEqual(t, len(pages), 3)
	n := len(pages)
	find(t, pages[n-1], fmt.Sprintf("Page %d of %d", n, n))
	find(t, pages[1], "Description")
	for _, page := range pages {
		for _, it := range page {
			assert.LessOrEqual(t, it.y+it.h, pageH, "nothing runs off the page")
		}
	}
}

func TestCompose_orderConfirmationWithShipping(t *testing.T) {
	d := sample("nl")
	d.Kind, d.Payable, d.DueDate, d.Number = documents.KindOrder, false, nil, "CO-1001"
	d.Lines = append(d.Lines, documents.Line{Shipping: true, QuantityMilli: 1000, UnitPriceMinor: 495, VATRateBasisPoints: 2100, AmountMinor: 495})

	got := texts(composed(t, d, style(layouts.StyleClassic)))

	assert.Contains(t, got, "Orderbevestiging CO-1001")
	assert.Contains(t, got, "Orderdatum")
	assert.Contains(t, got, "Verzending")
	assert.NotContains(t, got, "Vervaldatum")
	assert.NotContains(t, got, "Graag", "an order confirmation asks for no payment")
}

func TestCompose_feeAndTheDiscountTheLinesCarry(t *testing.T) {
	d := sample("nl")
	d.Lines = append(d.Lines, documents.Line{Fee: true, QuantityMilli: 1000, UnitPriceMinor: 100, VATRateBasisPoints: 2100, AmountMinor: 100})
	d.Discount = 250

	got := strings.Join(strings.Fields(texts(composed(t, d, style(layouts.StyleClassic)))), " ")

	assert.Contains(t, got, "Toeslag")
	assert.Contains(t, got, "incl. € 2,50 korting")
	assert.NotContains(t, strings.Join(strings.Fields(texts(composed(t, sample("nl"), style(layouts.StyleClassic)))), " "), "korting")
}

func TestCompose_longDescriptionsWrap(t *testing.T) {
	d := sample("pt-BR")
	d.Lines = []documents.Line{{Description: "Feijão preto — 1 kg, colheita nova, embalagem econômica para restaurantes e lanchonetes da região",
		QuantityMilli: 1000, UnitPriceMinor: 100, VATRateBasisPoints: 900, AmountMinor: 100}}

	page := composed(t, d, style(layouts.StyleClassic))[0]
	got := texts([][]item{page})

	assert.Contains(t, got, "Feijão preto — 1 kg")
	assert.Contains(t, got, "região", "the rest wraps onto the next line")
	assert.NotContains(t, got, "Feijão preto — 1 kg, colheita nova, embalagem econômica para restaurantes e lanchonetes da região\n")
}

func TestCompose_logoOnItsSide(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.Logo = &layouts.Logo{ContentType: "image/png", Data: []byte("png")}
	l.LogoSide = layouts.Right

	page, err := composeWith(sample("en"), l, func(*layouts.Logo) (float64, float64, bool) { return 300, 100, true })
	require.NoError(t, err)

	var logo item
	for _, it := range page[0] {
		if it.kind == imageItem {
			logo = it
		}
	}
	require.Equal(t, imageItem, logo.kind)
	assert.InDelta(t, pageW-margin, logo.x+logo.w, 0.01)
	maxW, maxH := logoBox(layouts.LogoMedium)
	assert.LessOrEqual(t, logo.w, maxW)
	assert.LessOrEqual(t, logo.h, maxH)
	assert.Greater(t, find(t, page[0], "Example Shop B.V.").y, logo.y+logo.h, "the sender block goes under a logo on its side")
}

func logoOf(t *testing.T, l layouts.Layout) item {
	t.Helper()
	l.Logo = &layouts.Logo{ContentType: "image/png", Data: []byte("png")}
	pages, err := composeWith(sample("en"), l, func(*layouts.Logo) (float64, float64, bool) { return 300, 100, true })
	require.NoError(t, err)
	for _, it := range pages[0] {
		if it.kind == imageItem {
			return it
		}
	}
	require.Fail(t, "no logo")
	return item{}
}

func TestCompose_logoSize(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.LogoSize = layouts.LogoSmall
	small := logoOf(t, l)
	l.LogoSize = layouts.LogoLarge
	large := logoOf(t, l)

	assert.Less(t, small.w, large.w)
	maxW, maxH := logoBox(layouts.LogoLarge)
	assert.LessOrEqual(t, large.w, maxW)
	assert.LessOrEqual(t, large.h, maxH)
}

func TestCompose_logoCentred(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.LogoSide, l.LogoSize = layouts.Center, layouts.LogoLarge

	logo := logoOf(t, l)

	assert.InDelta(t, pageW/2, logo.x+logo.w/2, 0.01)
}

func TestCompose_textSize(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.TextSize = layouts.TextSmall
	small := find(t, composed(t, sample("en"), l)[0], "Coffee beans").size
	l.TextSize = layouts.TextLarge
	large := find(t, composed(t, sample("en"), l)[0], "Coffee beans").size
	l.TextSize = ""
	normal := find(t, composed(t, sample("en"), l)[0], "Coffee beans").size

	assert.Less(t, small, normal)
	assert.Less(t, normal, large)
}

func TestCompose_hiddenSenderDetails(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.HiddenDetails = []layouts.SenderDetail{layouts.DetailCoC, layouts.DetailEmail}

	got := texts(composed(t, sample("nl"), l))

	assert.NotContains(t, got, "KvK 12345678")
	assert.NotContains(t, got, "shop@example.com")
	assert.Contains(t, got, "IBAN NL91ABNA0417164300")
	assert.Contains(t, got, "Btw-nr. NL123456782B01")
}

func TestCompose_hiddenFacts(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.HiddenFacts = []layouts.Fact{layouts.FactReference, layouts.FactDueDate}

	got := texts(composed(t, sample("nl"), l))

	assert.Contains(t, got, "Factuurdatum", "the date always shows")
	assert.NotContains(t, got, "Uw referentie")
	assert.NotContains(t, got, "Vervaldatum")
}

func TestCompose_hiddenPaymentText(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.HidePaymentText = true

	got := strings.Join(strings.Fields(texts(composed(t, sample("nl"), l))), " ")

	assert.NotContains(t, got, "Graag")
	assert.Contains(t, got, "Bedankt voor je bestelling", "the notes stay")
}

func TestCompose_paymentQRBesideHowToPay(t *testing.T) {
	l := style(layouts.StyleClassic)
	l.ShowPaymentQR = true
	page := composed(t, sample("nl"), l)[0]

	var qr item
	for _, it := range page {
		if it.kind == qrItem {
			qr = it
		}
	}
	require.Equal(t, qrItem, qr.kind)
	want, _ := documents.EPCPayload(sample("nl"))
	assert.Equal(t, want, qr.text)
	assert.InDelta(t, pageW-margin, qr.x+qr.w, 0.01, "at the right margin")
	assert.Equal(t, qr.w, qr.h)
	find(t, page, "Scan om te betalen")
	for _, it := range page {
		if it.kind == textItem && it.y >= qr.y && it.y < qr.y+qr.h && it.x < qr.x {
			assert.LessOrEqual(t, it.x+it.w, qr.x, "text beside the code stays clear of it: %q", it.text)
		}
	}
}

func TestCompose_paymentTextAsWritten(t *testing.T) {
	d := sample("en")
	d.Draft, d.PaymentText = true, "Pay within two weeks.\nThank you!"

	got := texts(composed(t, d, style(layouts.StyleClassic)))

	assert.Contains(t, got, "Pay within two weeks.", "a draft shows it too")
	assert.Contains(t, got, "Thank you!")
	assert.NotContains(t, got, "Please pay")

	d.PaymentText = ""
	assert.NotContains(t, texts(composed(t, d, style(layouts.StyleClassic))), "Pay within", "no text, nothing asked")
}

func TestCompose_noPaymentQRUnlessAsked(t *testing.T) {
	off := composed(t, sample("nl"), style(layouts.StyleClassic))[0]
	d := sample("nl")
	d.Draft = true
	l := style(layouts.StyleClassic)
	l.ShowPaymentQR = true
	draft := composed(t, d, l)[0]
	q := sample("nl")
	q.Kind, q.Payable = documents.KindQuote, false
	quote := composed(t, q, l)[0]

	for name, page := range map[string][]item{"switched off": off, "draft": draft, "quote": quote} {
		for _, it := range page {
			assert.NotEqual(t, qrItem, it.kind, name)
		}
	}
}

func TestCompose_customFieldsPrintAmongTheFacts(t *testing.T) {
	d := sample("nl")
	d.Fields = []documents.Field{{Label: "Inkoopnummer", Value: "PO-2026-17"}, {Label: "Vooruitbetaald", Value: "Ja"}}
	page := composed(t, d, style(layouts.StyleClassic))[0]

	ref, field := find(t, page, "Uw referentie"), find(t, page, "Inkoopnummer")
	assert.Equal(t, ref.y, field.y, "in the facts row")
	assert.Greater(t, field.x, ref.x, "after the references")
	assert.Greater(t, find(t, page, "PO-2026-17").y, field.y)
	find(t, page, "Vooruitbetaald")
}
