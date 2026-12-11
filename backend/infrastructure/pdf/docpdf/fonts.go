package docpdf

import (
	"embed"
	"fmt"

	"github.com/go-pdf/fpdf"

	"github.com/adirkuhn/commerceos/domain/layouts"
)

// fontFiles are openly licensed (SIL OFL 1.1) fonts, licences beside
// them. fpdf embeds the glyphs a document uses, so every viewer draws the
// same letters at the same widths -- core PDF fonts are left to the
// viewer and come out with odd spacing.
//
//go:embed fonts/*/*.ttf
var fontFiles embed.FS

// family is the name every document's text font goes by in the PDF.
const family = "doc"

var faces = map[layouts.Font][2]string{
	layouts.FontSans:  {"fonts/sourcesans/SourceSans3-Regular.ttf", "fonts/sourcesans/SourceSans3-Bold.ttf"},
	layouts.FontSerif: {"fonts/gelasio/Gelasio-Regular.ttf", "fonts/gelasio/Gelasio-Bold.ttf"},
}

// newPDF is an empty A4 document with the layout's font loaded.
func newPDF(font layouts.Font) (*fpdf.Fpdf, error) {
	files, ok := faces[font]
	if !ok {
		files = faces[layouts.FontSans]
	}
	return withFonts(fpdf.New("P", "mm", "A4", ""), files)
}

// withFonts readies an empty document: no margins or page breaks, the
// regular and bold faces in files loaded as family.
func withFonts(pdf *fpdf.Fpdf, files [2]string) (*fpdf.Fpdf, error) {
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	for i, style := range []string{"", "B"} {
		data, err := fontFiles.ReadFile(files[i])
		if err != nil {
			return nil, fmt.Errorf("docpdf: font: %w", err)
		}
		pdf.AddUTF8FontFromBytes(family, style, data)
	}
	if err := pdf.Error(); err != nil {
		return nil, fmt.Errorf("docpdf: font: %w", err)
	}
	return pdf, nil
}
