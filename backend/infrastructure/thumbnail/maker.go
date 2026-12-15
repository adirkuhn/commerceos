// Package thumbnail draws the small pictures of incoming documents shown
// in hover cards: images are scaled here, a PDF's first page is rendered
// by the OCR service (cmd/ocrd), which has the PDF renderer.
package thumbnail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // Decoders for the pictures of images.
	"image/jpeg"
	_ "image/png"

	"golang.org/x/image/draw"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ocr"
)

// The box a thumbnail fits in, in pixels: twice the size it is shown at,
// so it stays sharp on a high-density screen. A portrait A4 page fills
// the width.
const (
	Width     = 320
	MaxHeight = 480
)

// maxPixels caps the size of an image that is decoded, so a small file
// cannot claim gigabytes of memory.
const maxPixels = 50_000_000

const quality = 80

// Maker draws thumbnails (application/incoming.ThumbnailMaker).
type Maker struct {
	ocr ocr.Service
}

// New returns a maker that asks svc to render PDF pages.
func New(svc ocr.Service) *Maker { return &Maker{ocr: svc} }

// Make implements application/incoming.ThumbnailMaker.
func (m *Maker) Make(ctx context.Context, f appincoming.File) ([]byte, error) {
	var src []byte
	switch incoming.BaseType(f.ContentType) {
	case "image/png", "image/jpeg":
		src = f.Data
	case "application/pdf":
		page, err := m.ocr.RenderAt(ctx, ocr.File{Name: f.Name, ContentType: "application/pdf", Data: f.Data}, 1, MaxHeight)
		switch {
		case errors.Is(err, ocr.ErrUnsupported), errors.Is(err, ocr.ErrNoPage):
			return nil, fmt.Errorf("%w: %w", incoming.ErrNoThumbnail, err)
		case err != nil:
			return nil, fmt.Errorf("%w: %w", incoming.ErrThumbnailUnavailable, err)
		}
		src = page.PNG
	default:
		return nil, incoming.ErrNoThumbnail
	}
	img, err := decode(src)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", incoming.ErrNoThumbnail, err)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, fit(img), &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decode(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, fmt.Errorf("%dx%d pixels is too large", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// fit scales img down into the box (never up), on white: a JPEG has no
// transparency.
func fit(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > Width {
		w, h = Width, max(1, h*Width/w)
	}
	if h > MaxHeight {
		w, h = max(1, w*MaxHeight/h), MaxHeight
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}
