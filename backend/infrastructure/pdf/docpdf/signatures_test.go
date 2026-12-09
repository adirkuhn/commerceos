package docpdf

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
)

func stroke(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for x := 10; x < 290; x++ {
		img.Set(x, 50, color.Black)
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func signedQuote(t *testing.T, lang string) documents.Document {
	d := sample(lang)
	d.Kind, d.Payable, d.Number = documents.KindQuote, false, "Q-0007"
	at := time.Date(2026, 12, 3, 14, 5, 6, 0, time.UTC)
	d.Signatures = []documents.Signature{
		{Name: "Example Shop B.V.", Image: stroke(t), SignedAt: at.Add(-time.Hour), Shop: true},
		{Name: "Jan Voorbeeld", Email: "jan@example.com", Image: stroke(t), IP: "192.0.2.1", UserAgent: "Mozilla/5.0 (X11; Linux x86_64)", SignedAt: at},
	}
	return d
}

func TestCompose_signaturesOnAPageOfTheirOwn(t *testing.T) {
	pages := composed(t, signedQuote(t, "nl"), style(layouts.StyleClassic))
	last := pages[len(pages)-1]
	require.Greater(t, len(pages), 1)

	find(t, last, "Handtekeningen")
	find(t, last, "Namens Example Shop")
	find(t, last, "Geaccepteerd door")
	find(t, last, "Jan Voorbeeld")
	find(t, last, "jan@example.com")
	find(t, last, "2026-12-03 14:05:06")
	find(t, last, "192.0.2.1")
	var sigs int
	for _, it := range last {
		if it.kind == signatureItem {
			sigs++
		}
	}
	assert.Equal(t, 2, sigs)
	assert.NotContains(t, texts(pages[:len(pages)-1]), "Handtekeningen")
}

func TestCompose_noSignaturesNoPage(t *testing.T) {
	d := sample("en")
	d.Kind = documents.KindQuote
	assert.NotContains(t, texts(composed(t, d, style(layouts.StyleClassic))), "Signatures")
}

func TestRender_signedQuote(t *testing.T) {
	data, err := Render(signedQuote(t, "en"), style(layouts.StyleClassic), Uncompressed())
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(data, []byte("%PDF")))
	assert.Contains(t, string(data), "/Subtype /Image")
	assert.GreaterOrEqual(t, strings.Count(string(data), "/Subtype /Image"), 2)
}
