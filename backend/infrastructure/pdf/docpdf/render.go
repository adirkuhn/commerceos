// Package docpdf draws a sales document (domain/documents) as an A4 PDF
// in a shop's layout (domain/layouts), with go-pdf/fpdf. The words follow
// the document's language. Core fonts only (Helvetica, Times), so text is
// written in Windows-1252: enough for Dutch, English and Portuguese.
package docpdf

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
)

type options struct{ compress bool }

// Option changes how the PDF is written.
type Option func(*options)

// Uncompressed leaves the page text readable in the file (for tests).
func Uncompressed() Option { return func(o *options) { o.compress = false } }

const (
	pageW  = 210.0
	margin = 18.0
	inner  = pageW - 2*margin
)

type page struct {
	pdf    *fpdf.Fpdf
	tr     func(string) string
	d      documents.Document
	l      layouts.Layout
	lb     labels
	font   string
	size   float64 // base text size
	accent [3]int
}

// Render writes d as a PDF in layout l.
func Render(d documents.Document, l layouts.Layout, opts ...Option) ([]byte, error) {
	o := options{compress: true}
	for _, opt := range opts {
		opt(&o)
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(o.compress)
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(true, 28)
	pdf.AliasNbPages("{nb}")
	p := &page{pdf: pdf, tr: pdf.UnicodeTranslatorFromDescriptor(""), d: d, l: l, lb: labelsFor(d.Language), font: "Helvetica", size: 9.5, accent: hexRGB(l.AccentColor)}
	if l.Font == layouts.FontSerif {
		p.font = "Times"
		p.size = 10.5
	}
	if l.Style == layouts.StyleCompact {
		p.size -= 1.5
	}
	pdf.SetTitle(p.lb.title(d.Kind)+" "+d.Number, true)
	pdf.SetAuthor(d.Sender.Name, true)
	pdf.SetFooterFunc(p.footer)
	pdf.AddPage()

	p.header()
	p.addresses()
	p.lines()
	p.totals()
	p.closing()

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("docpdf.Render: %w", err)
	}
	return buf.Bytes(), nil
}

func (p *page) text(style string, size float64) {
	p.pdf.SetFont(p.font, style, size)
}

func (p *page) ink(gray int) { p.pdf.SetTextColor(gray, gray, gray) }

func (p *page) accentInk() { p.pdf.SetTextColor(p.accent[0], p.accent[1], p.accent[2]) }

// header: the shop's name and address, the logo, and in the modern style
// a band in the accent colour behind them.
func (p *page) header() {
	pdf := p.pdf
	top := margin
	nameSize := 18.0
	if p.l.Style == layouts.StyleCompact {
		nameSize = 13
	}
	if p.l.Style == layouts.StyleModern {
		pdf.SetFillColor(p.accent[0], p.accent[1], p.accent[2])
		pdf.Rect(0, 0, pageW, 34, "F")
		top = 10
	}
	logoW := 0.0
	if p.l.Logo != nil {
		logoW = p.logo(top)
	}
	nameX, align := margin, "L"
	width := inner - logoW - 4
	if logoW > 0 && p.l.LogoSide == layouts.Left {
		nameX = margin + logoW + 4
	}
	if p.l.Style == layouts.StyleModern {
		pdf.SetTextColor(255, 255, 255)
	} else {
		p.accentInk()
	}
	p.text("B", nameSize)
	pdf.SetXY(nameX, top)
	pdf.CellFormat(width, nameSize*0.45, p.tr(p.d.Sender.Name), "", 2, align, false, 0, "")
	p.text("", p.size-1)
	if p.l.Style == layouts.StyleModern {
		pdf.SetTextColor(235, 235, 235)
	} else {
		p.ink(90)
	}
	for _, line := range p.d.Sender.Lines {
		pdf.SetX(nameX)
		pdf.CellFormat(width, 4.2, p.tr(line), "", 2, align, false, 0, "")
	}
	y := pdf.GetY() + 2
	if p.l.Style == layouts.StyleModern {
		y = 40
	} else if p.l.Style == layouts.StyleClassic {
		pdf.SetDrawColor(p.accent[0], p.accent[1], p.accent[2])
		pdf.SetLineWidth(0.4)
		pdf.Line(margin, y+1, pageW-margin, y+1)
		y += 4
	}
	if p.d.Draft {
		p.text("B", 11)
		pdf.SetTextColor(200, 60, 60)
		pdf.SetXY(margin, y)
		pdf.CellFormat(inner, 5, p.tr(p.lb.draft), "", 2, "R", false, 0, "")
		y += 2
	}
	pdf.SetY(y + 4)
}

// logo draws the logo at most 40 x 20 mm on its side; it returns the
// width it took.
func (p *page) logo(top float64) float64 {
	kind := "PNG"
	if p.l.Logo.ContentType == "image/jpeg" {
		kind = "JPG"
	}
	opt := fpdf.ImageOptions{ImageType: kind, ReadDpi: true}
	info := p.pdf.RegisterImageOptionsReader("logo", opt, bytes.NewReader(p.l.Logo.Data))
	if info == nil || p.pdf.Err() {
		// A broken logo must not stop the document: leave it out.
		p.pdf.ClearError()
		return 0
	}
	w, h := info.Width(), info.Height()
	scale := min(40/w, 20/h)
	w, h = w*scale, h*scale
	x := margin
	if p.l.LogoSide == layouts.Right {
		x = pageW - margin - w
	}
	p.pdf.ImageOptions("logo", x, top, w, h, false, opt, 0, "")
	return w
}

// addresses: who it is for on the address side (a window envelope's
// place when left), the title and details on the other.
func (p *page) addresses() {
	pdf := p.pdf
	y := pdf.GetY()
	half := inner/2 - 4
	toX, metaX := margin, margin+inner/2+4
	if p.l.AddressSide == layouts.Right {
		toX, metaX = metaX, margin
	}

	pdf.SetXY(toX, y)
	p.text("B", p.size+1)
	p.ink(20)
	pdf.MultiCell(half, 5, p.tr(p.d.Recipient.Name), "", "L", false)
	p.text("", p.size)
	p.ink(50)
	lines := p.d.Recipient.Lines
	if p.d.Recipient.VATNumber != "" {
		lines = append(lines, p.lb.vatNumber+" "+p.d.Recipient.VATNumber)
	}
	for _, line := range lines {
		pdf.SetX(toX)
		pdf.MultiCell(half, 4.6, p.tr(line), "", "L", false)
	}
	addressEnd := pdf.GetY()

	pdf.SetXY(metaX, y)
	p.text("B", p.size+8)
	p.accentInk()
	pdf.CellFormat(half, 9, p.tr(p.lb.title(p.d.Kind)), "", 2, "L", false, 0, "")
	for _, row := range p.metaRows() {
		pdf.SetX(metaX)
		p.text("", p.size-0.5)
		p.ink(110)
		pdf.CellFormat(half*0.45, 4.8, p.tr(row[0]), "", 0, "L", false, 0, "")
		p.text("B", p.size-0.5)
		p.ink(30)
		pdf.CellFormat(half*0.55, 4.8, p.tr(row[1]), "", 2, "L", false, 0, "")
	}
	pdf.SetY(max(addressEnd, pdf.GetY()) + 10)
}

func (p *page) metaRows() [][2]string {
	var rows [][2]string
	add := func(label, value string) {
		if value != "" {
			rows = append(rows, [2]string{label, value})
		}
	}
	add(p.lb.number, p.d.Number)
	add(p.lb.date, date(p.d.Date))
	if p.d.Payable {
		add(p.lb.dueDate, date(p.d.DueDate))
	}
	add(p.lb.validUntil, date(p.d.ValidUntil))
	add(p.lb.credits, p.d.CreditsNumber)
	add(p.lb.reference, p.d.Reference)
	return rows
}

// columns: description, quantity, unit price, VAT, amount.
var colW = [5]float64{inner - 22 - 28 - 16 - 30, 22, 28, 16, 30}

func (p *page) lines() {
	pdf := p.pdf
	p.text("B", p.size-0.5)
	p.accentInk()
	heads := []string{p.lb.description, p.lb.quantity, p.lb.unitPrice, p.lb.vat, p.lb.amount}
	aligns := []string{"L", "R", "R", "R", "R"}
	for i, h := range heads {
		pdf.CellFormat(colW[i], 6, p.tr(h), "", 0, aligns[i], false, 0, "")
	}
	pdf.Ln(6)
	pdf.SetDrawColor(p.accent[0], p.accent[1], p.accent[2])
	pdf.SetLineWidth(0.3)
	pdf.Line(margin, pdf.GetY(), pageW-margin, pdf.GetY())
	pdf.Ln(1.5)

	rowH := 5.0
	if p.l.Style == layouts.StyleCompact {
		rowH = 4.2
	}
	p.text("", p.size)
	for _, l := range p.d.Lines {
		description := l.Description
		if l.Shipping {
			description = p.lb.shipping
		}
		desc := p.wrap(description, colW[0]-2)
		if len(desc) == 0 {
			desc = []string{""}
		}
		h := rowH * float64(len(desc))
		if pdf.GetY()+h > 297-30 {
			pdf.AddPage()
		}
		y := pdf.GetY()
		p.ink(30)
		for i, line := range desc {
			pdf.SetXY(margin, y+float64(i)*rowH)
			pdf.CellFormat(colW[0], rowH, line, "", 0, "L", false, 0, "")
		}
		pdf.SetXY(margin+colW[0], y)
		cells := []string{quantity(l.QuantityMilli, p.d.Language), money(l.UnitPriceMinor, p.d.Currency, p.d.Language),
			rate(l.VATRateBasisPoints, p.d.Language), money(l.AmountMinor, p.d.Currency, p.d.Language)}
		for i, c := range cells {
			pdf.CellFormat(colW[i+1], rowH, p.tr(c), "", 0, "R", false, 0, "")
		}
		pdf.SetY(y + h + 0.8)
		pdf.SetDrawColor(225, 225, 225)
		pdf.SetLineWidth(0.1)
		pdf.Line(margin, pdf.GetY(), pageW-margin, pdf.GetY())
		pdf.Ln(0.8)
	}
	pdf.Ln(3)
}

func (p *page) totals() {
	pdf := p.pdf
	labelW, valueW := 55.0, 30.0
	x := pageW - margin - labelW - valueW
	row := func(label, value string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		pdf.SetX(x)
		p.text(style, p.size)
		p.ink(60)
		pdf.CellFormat(labelW, 5.2, p.tr(label), "", 0, "L", false, 0, "")
		p.ink(20)
		pdf.CellFormat(valueW, 5.2, p.tr(value), "", 1, "R", false, 0, "")
	}
	m := func(v int64) string { return money(v, p.d.Currency, p.d.Language) }
	row(p.lb.subtotal, m(p.d.Net), false)
	for _, r := range p.d.ByRate {
		row(fmt.Sprintf(p.lb.vatOn, rate(r.RateBasisPoints, p.d.Language), m(r.Net)), m(r.VAT), false)
	}
	pdf.SetDrawColor(p.accent[0], p.accent[1], p.accent[2])
	pdf.SetLineWidth(0.4)
	pdf.Line(x, pdf.GetY()+0.5, pageW-margin, pdf.GetY()+0.5)
	pdf.Ln(1.5)
	pdf.SetX(x)
	p.text("B", p.size+2)
	p.accentInk()
	pdf.CellFormat(labelW, 7, p.tr(p.lb.total), "", 0, "L", false, 0, "")
	pdf.CellFormat(valueW, 7, p.tr(m(p.d.Gross)), "", 1, "R", false, 0, "")
	pdf.Ln(4)
}

// closing: notes, how to pay, the quote's validity and VAT remarks.
func (p *page) closing() {
	pdf := p.pdf
	var paras []string
	if p.d.Notes != "" {
		paras = append(paras, p.d.Notes)
	}
	s := p.d.Sender
	if p.d.Payable && !p.d.Draft && s.IBAN != "" {
		to := s.IBAN
		if holder := firstNonEmpty(s.BankAccountName, s.LegalName); holder != "" {
			to += " (" + holder + ")"
		}
		total := money(p.d.Gross, p.d.Currency, p.d.Language)
		if p.d.DueDate != nil {
			paras = append(paras, fmt.Sprintf(p.lb.payBefore, total, date(p.d.DueDate), to, p.d.Number))
		} else {
			paras = append(paras, fmt.Sprintf(p.lb.payNoDate, total, to, p.d.Number))
		}
	}
	if p.d.Kind == documents.KindQuote && p.d.ValidUntil != nil {
		paras = append(paras, fmt.Sprintf(p.lb.quoteValid, date(p.d.ValidUntil)))
	}
	if p.d.PricesIncludeTax {
		paras = append(paras, p.lb.pricesInclVAT)
	}
	if s.SmallBusinessScheme {
		paras = append(paras, p.lb.kor)
	}
	p.text("", p.size)
	p.ink(50)
	for _, para := range paras {
		pdf.MultiCell(inner, 4.8, p.tr(para), "", "L", false)
		pdf.Ln(1.5)
	}
}

// footer: the layout's own text, then the shop's registration and bank
// details, and the page number.
func (p *page) footer() {
	pdf := p.pdf
	s := p.d.Sender
	pdf.SetY(-24)
	pdf.SetDrawColor(220, 220, 220)
	pdf.SetLineWidth(0.2)
	pdf.Line(margin, pdf.GetY(), pageW-margin, pdf.GetY())
	pdf.Ln(1.5)
	p.text("", 7.5)
	p.ink(110)
	if p.l.Footer != "" {
		pdf.MultiCell(inner, 3.6, p.tr(p.l.Footer), "", "C", false)
	}
	var parts []string
	add := func(label, v string) {
		if v = strings.TrimSpace(v); v != "" {
			parts = append(parts, strings.TrimSpace(label+" "+v))
		}
	}
	add("", s.LegalName)
	add(p.lb.coc, s.ChamberOfCommerce)
	add(p.lb.vatNumber, s.VATNumber)
	add(p.lb.iban, s.IBAN)
	add(p.lb.bic, s.BIC)
	add("", s.Email)
	add("", s.Phone)
	add("", s.Website)
	pdf.MultiCell(inner, 3.6, p.tr(strings.Join(parts, "  ·  ")), "", "C", false)
	pdf.CellFormat(inner, 3.6, p.tr(fmt.Sprintf(p.lb.page, pdf.PageNo(), "{nb}")), "", 0, "R", false, 0, "")
}

// wrap breaks text into lines no wider than width in the current font,
// at spaces (a word wider than the line gets a line of its own). It
// measures the text as written to the page (Windows-1252), which fpdf's
// own SplitText cannot take: it reads its input as UTF-8.
func (p *page) wrap(text string, width float64) []string {
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			candidate := word
			if line != "" {
				candidate = line + " " + word
			}
			if line != "" && p.pdf.GetStringWidth(p.tr(candidate)) > width {
				lines = append(lines, p.tr(line))
				line = word
				continue
			}
			line = candidate
		}
		lines = append(lines, p.tr(line))
	}
	return lines
}

func hexRGB(s string) [3]int {
	if len(s) != 7 {
		return [3]int{31, 41, 55}
	}
	var out [3]int
	for i := range out {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return [3]int{31, 41, 55}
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
