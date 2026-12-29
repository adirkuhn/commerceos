package docpdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
)

// pxPerMM is the preview's resolution: an A4 page 840 pixels wide.
const pxPerMM = 4.0

var (
	fontsOnce sync.Once
	parsed    map[string]*opentype.Font
	parseErr  error
)

// faceFiles parses the embedded fonts once.
func faceFiles() (map[string]*opentype.Font, error) {
	fontsOnce.Do(func() {
		parsed = map[string]*opentype.Font{}
		for _, files := range faces {
			for _, f := range files {
				data, err := fontFiles.ReadFile(f)
				if err != nil {
					parseErr = err
					return
				}
				if parsed[f], err = opentype.Parse(data); err != nil {
					parseErr = err
					return
				}
			}
		}
	})
	return parsed, parseErr
}

// RenderPNG draws the document's first page as an image, as the PDF would
// show it: the layout editor's preview.
func RenderPNG(d documents.Document, l layouts.Layout) ([]byte, error) {
	pages, _, err := build(d, l, decodeLogo)
	if err != nil {
		return nil, fmt.Errorf("docpdf.RenderPNG: %w", err)
	}
	fonts, err := faceFiles()
	if err != nil {
		return nil, fmt.Errorf("docpdf.RenderPNG: font: %w", err)
	}
	files, ok := faces[l.Font]
	if !ok {
		files = faces[layouts.FontSans]
	}
	p := &painter{
		img:   image.NewRGBA(image.Rect(0, 0, px(pageW), px(pageH))),
		fonts: [2]*opentype.Font{fonts[files[0]], fonts[files[1]]},
		faces: map[faceKey]font.Face{},
	}
	defer p.close()
	draw.Draw(p.img, p.img.Bounds(), image.White, image.Point{}, draw.Src)
	var logo image.Image
	if l.Logo != nil {
		logo, _, _ = image.Decode(bytes.NewReader(l.Logo.Data))
	}
	for _, it := range pages[0] {
		if err := p.paint(it, logo); err != nil {
			return nil, fmt.Errorf("docpdf.RenderPNG: %w", err)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, p.img); err != nil {
		return nil, fmt.Errorf("docpdf.RenderPNG: %w", err)
	}
	return buf.Bytes(), nil
}

func px(mm float64) int { return int(math.Round(mm * pxPerMM)) }

type faceKey struct {
	bold bool
	size float64
}

type painter struct {
	img   *image.RGBA
	fonts [2]*opentype.Font
	faces map[faceKey]font.Face
}

func (p *painter) close() {
	for _, f := range p.faces {
		_ = f.Close()
	}
}

func (p *painter) face(bold bool, size float64) (font.Face, error) {
	k := faceKey{bold, size}
	if f, ok := p.faces[k]; ok {
		return f, nil
	}
	which := p.fonts[0]
	if bold {
		which = p.fonts[1]
	}
	// size is in points; a point is 25.4/72 mm.
	f, err := opentype.NewFace(which, &opentype.FaceOptions{Size: size * 25.4 / 72 * pxPerMM, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, err
	}
	p.faces[k] = f
	return f, nil
}

func rgba(c rgb) color.RGBA { return color.RGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255} } // #nosec G115 -- the fixed document colours, each channel 0-255

func (p *painter) paint(it item, logo image.Image) error {
	switch it.kind {
	case textItem:
		f, err := p.face(it.bold, it.size)
		if err != nil {
			return err
		}
		width := font.MeasureString(f, it.text).Ceil()
		x := px(it.x)
		switch it.align {
		case "R":
			x = px(it.x+it.w) - width
		case "C":
			x = px(it.x) + (px(it.w)-width)/2
		}
		m := f.Metrics()
		// Centred in its box, as the PDF's cells are.
		baseline := px(it.y) + (px(it.h)-(m.Ascent+m.Descent).Ceil())/2 + m.Ascent.Ceil()
		dr := font.Drawer{Dst: p.img, Src: image.NewUniform(rgba(it.color)), Face: f, Dot: fixed.P(x, baseline)}
		dr.DrawString(it.text)
	case ruleItem:
		thick := max(1, px(it.lineW))
		r := image.Rect(px(it.x), px(it.y)-thick/2, px(it.x+it.w)+thick/2, px(it.y+it.h)+thick-thick/2)
		if it.w == 0 {
			r = image.Rect(px(it.x)-thick/2, px(it.y), px(it.x)+thick-thick/2, px(it.y+it.h))
		}
		draw.Draw(p.img, r, image.NewUniform(rgba(it.color)), image.Point{}, draw.Src)
	case fillItem:
		draw.Draw(p.img, image.Rect(px(it.x), px(it.y), px(it.x+it.w), px(it.y+it.h)), image.NewUniform(rgba(it.color)), image.Point{}, draw.Src)
	case imageItem:
		if logo != nil {
			draw.CatmullRom.Scale(p.img, image.Rect(px(it.x), px(it.y), px(it.x+it.w), px(it.y+it.h)), logo, logo.Bounds(), draw.Over, nil)
		}
	case qrItem:
		if code, err := qrcode.New(it.text, qrcode.Medium); err == nil {
			size := px(it.w)
			draw.NearestNeighbor.Scale(p.img, image.Rect(px(it.x), px(it.y), px(it.x)+size, px(it.y)+size), code.Image(size), image.Rect(0, 0, size, size), draw.Over, nil)
		}
	}
	return nil
}
