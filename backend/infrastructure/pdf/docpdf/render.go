// Package docpdf draws a sales document (domain/documents) as an A4 PDF
// in a shop's layout (domain/layouts), with go-pdf/fpdf. compose lays the
// page out (where every line, rule and band goes); Render paints it. The
// words follow the document's language; the fonts are embedded.
package docpdf

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
)

type options struct{ compress bool }

// Option changes how the PDF is written.
type Option func(*options)

// Uncompressed leaves the page streams readable in the file (for tests).
func Uncompressed() Option { return func(o *options) { o.compress = false } }

// Render writes d as a PDF in layout l.
func Render(d documents.Document, l layouts.Layout, opts ...Option) ([]byte, error) {
	o := options{compress: true}
	for _, opt := range opts {
		opt(&o)
	}
	pages, pdf, err := build(d, l, decodeLogo)
	if err != nil {
		return nil, fmt.Errorf("docpdf.Render: %w", err)
	}
	pdf.SetCompression(o.compress)
	lb := labelsFor(d.Language)
	pdf.SetTitle(strings.TrimSpace(lb.title(d.Kind)+" "+d.Number), true)
	pdf.SetAuthor(firstNonEmpty(d.Sender.Name, d.Sender.LegalName), true)
	logo := registerLogo(pdf, l.Logo)
	sigs := make([][]byte, len(d.Signatures))
	for i, s := range d.Signatures {
		sigs[i] = s.Image
	}
	sigNames := registerSignatures(pdf, sigs)
	for _, page := range pages {
		pdf.AddPage()
		for _, it := range page {
			if it.kind == signatureItem {
				paintSignature(pdf, it, sigNames[it.sig], sigs[it.sig])
				continue
			}
			paint(pdf, it, logo)
		}
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("docpdf.Render: %w", err)
	}
	return buf.Bytes(), nil
}

// registerLogo loads the logo into the PDF; "" when there is none or it
// cannot be read -- a broken logo must not stop the document.
func registerLogo(pdf *fpdf.Fpdf, logo *layouts.Logo) string {
	if logo == nil {
		return ""
	}
	kind := "PNG"
	if logo.ContentType == "image/jpeg" {
		kind = "JPG"
	}
	info := pdf.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: kind}, bytes.NewReader(logo.Data))
	if info == nil || pdf.Err() {
		pdf.ClearError()
		return ""
	}
	return "logo"
}

func paint(pdf *fpdf.Fpdf, it item, logo string) {
	switch it.kind {
	case textItem:
		style := ""
		if it.bold {
			style = "B"
		}
		pdf.SetFont(family, style, it.size)
		pdf.SetTextColor(it.color[0], it.color[1], it.color[2])
		pdf.SetXY(it.x, it.y)
		pdf.CellFormat(it.w, it.h, it.text, "", 0, it.align, false, 0, "")
	case ruleItem:
		pdf.SetDrawColor(it.color[0], it.color[1], it.color[2])
		pdf.SetLineWidth(it.lineW)
		pdf.Line(it.x, it.y, it.x+it.w, it.y+it.h)
	case fillItem:
		pdf.SetFillColor(it.color[0], it.color[1], it.color[2])
		pdf.Rect(it.x, it.y, it.w, it.h, "F")
	case imageItem:
		if logo != "" {
			pdf.ImageOptions(logo, it.x, it.y, it.w, it.h, false, fpdf.ImageOptions{}, 0, "")
		}
	case qrItem:
		paintQR(pdf, it)
	}
}

// paintQR draws a payment code; one that cannot be made is left out.
func paintQR(pdf *fpdf.Fpdf, it item) {
	data, err := qrcode.Encode(it.text, qrcode.Medium, 512)
	if err != nil {
		return
	}
	opt := fpdf.ImageOptions{ImageType: "PNG"}
	if info := pdf.RegisterImageOptionsReader("payment-qr", opt, bytes.NewReader(data)); info == nil || pdf.Err() {
		pdf.ClearError()
		return
	}
	pdf.ImageOptions("payment-qr", it.x, it.y, it.w, it.h, false, opt, 0, "")
}

func hexRGB(s string) rgb {
	if len(s) != 7 {
		return inkColor
	}
	var out rgb
	for i := range out {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return inkColor
		}
		out[i] = int(v)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// Renderer is Render and Filename as one value (application/documents).
type Renderer struct{}

func (Renderer) Render(d documents.Document, l layouts.Layout) ([]byte, error) { return Render(d, l) }
func (Renderer) Filename(d documents.Document) string                          { return Filename(d) }
func (Renderer) RenderPNG(d documents.Document, l layouts.Layout) ([]byte, error) {
	return RenderPNG(d, l)
}
