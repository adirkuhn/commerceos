package docpdf_test

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/infrastructure/pdf/docpdf"
)

func TestRenderPNG_firstPageAsAnImage(t *testing.T) {
	for _, style := range []layouts.Style{layouts.StyleClassic, layouts.StyleModern, layouts.StyleCompact} {
		l := layout(style)
		l.LogoSide = layouts.Center
		out, err := docpdf.RenderPNG(invoice("nl"), l)
		require.NoError(t, err)

		img, err := png.Decode(bytes.NewReader(out))
		require.NoError(t, err)
		b := img.Bounds()
		assert.InDelta(t, 297.0/210.0, float64(b.Dy())/float64(b.Dx()), 0.01, "an A4 page")
		assert.GreaterOrEqual(t, b.Dx(), 800)

		// Something is drawn: the page is not all white.
		dark := 0
		for y := b.Min.Y; y < b.Max.Y; y += 3 {
			for x := b.Min.X; x < b.Max.X; x += 3 {
				r, g, bl, _ := img.At(x, y).RGBA()
				if r+g+bl < 3*0x8000 {
					dark++
				}
			}
		}
		assert.Greater(t, dark, 200, style)
	}
}

func TestRenderPNG_modernStripInTheAccent(t *testing.T) {
	out, err := docpdf.RenderPNG(invoice("en"), layout(layouts.StyleModern))
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(out))
	require.NoError(t, err)

	r, g, b, _ := img.At(img.Bounds().Dx()/2, 2).RGBA()
	assert.Equal(t, []uint32{15, 118, 110}, []uint32{r >> 8, g >> 8, b >> 8})
}
