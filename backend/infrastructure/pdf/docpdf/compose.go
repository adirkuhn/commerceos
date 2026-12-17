package docpdf

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // logos may be JPEG
	_ "image/png"  // or PNG
	"math"
	"strings"

	"github.com/go-pdf/fpdf"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
)

// The page, in millimetres. The customer's address sits where a window
// envelope shows it; the shop's details stand in a column on the other
// side.
const (
	pageW        = 210.0
	pageH        = 297.0
	margin       = 20.0
	inner        = pageW - 2*margin
	top          = 16.0
	windowTop    = 50.0
	windowW      = 85.0
	rightWindowX = pageW - margin - windowW
	senderW      = 62.0
	senderRightX = pageW - margin - senderW
	titleMinTop  = 98.0
	bodyBottom   = 272.0
	footerRule   = 280.0
	stripH       = 5.0
)

type itemKind int

const (
	textItem itemKind = iota + 1
	ruleItem
	fillItem
	imageItem
	// qrItem is a payment QR code; its text is what it encodes.
	qrItem
	// signatureItem is a drawn signature: the document's Signatures[sig].
	signatureItem
)

type rgb [3]int

var (
	inkColor   = rgb{30, 34, 40}
	mutedColor = rgb{104, 111, 122}
	hairColor  = rgb{218, 222, 228}
	draftColor = rgb{185, 56, 56}
)

// item is one thing drawn on a page. Text is a line in a box (x, y its
// top left, w wide, h high) aligned in it; a rule runs from x to x+w at
// y; a fill is a box; an image is the layout's logo.
type item struct {
	kind  itemKind
	x, y  float64
	w, h  float64
	text  string
	bold  bool
	size  float64 // points
	align string
	color rgb
	lineW float64
	sig   int
}

// logoBox is the most room a logo of the size takes, in millimetres.
func logoBox(size layouts.LogoSize) (w, h float64) {
	switch size {
	case layouts.LogoSmall:
		return 35, 12
	case layouts.LogoLarge:
		return 70, 30
	}
	return 50, 20
}

// logoSize reports a logo's size in pixels, or false when it cannot be
// read (it is then left out).
type logoSize func(*layouts.Logo) (w, h float64, ok bool)

func decodeLogo(l *layouts.Logo) (float64, float64, bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(l.Data))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return 0, 0, false
	}
	return float64(cfg.Width), float64(cfg.Height), true
}

// compose lays the document out on pages.
func compose(d documents.Document, l layouts.Layout) ([][]item, error) {
	return composeWith(d, l, decodeLogo)
}

func composeWith(d documents.Document, l layouts.Layout, logo logoSize) ([][]item, error) {
	pages, _, err := build(d, l, logo)
	return pages, err
}

// build lays the document out, measuring text with the PDF it returns.
func build(d documents.Document, l layouts.Layout, logo logoSize) ([][]item, *fpdf.Fpdf, error) {
	pdf, err := newPDF(l.Font)
	if err != nil {
		return nil, nil, err
	}
	c := &composer{pdf: pdf, d: d, l: l, lb: labelsFor(d.Language), logo: logo, accent: hexRGB(l.AccentColor)}
	c.size = 9.5
	if l.Font == layouts.FontSerif {
		c.size = 9
	}
	if l.Style == layouts.StyleCompact {
		c.size -= 1
	}
	switch l.TextSize {
	case layouts.TextSmall:
		c.size -= 1
	case layouts.TextLarge:
		c.size += 1
	}
	c.strong = inkColor
	if l.Style == layouts.StyleModern {
		c.strong = c.accent
	}
	c.compose()
	return c.pages, pdf, nil
}

type composer struct {
	pdf    *fpdf.Fpdf
	d      documents.Document
	l      layouts.Layout
	lb     labels
	logo   logoSize
	size   float64
	accent rgb
	strong rgb // headings and heavy rules
	pages  [][]item
	y      float64
}

func (c *composer) compose() {
	c.newPage()
	c.head()
	c.facts()
	c.table()
	c.totals()
	c.closing()
	c.signatures()
	for i := range c.pages {
		c.footer(i)
	}
}

func (c *composer) add(it item) { c.pages[len(c.pages)-1] = append(c.pages[len(c.pages)-1], it) }

func (c *composer) newPage() {
	c.pages = append(c.pages, nil)
	c.y = top + 4
	if c.l.Style == layouts.StyleModern {
		c.add(item{kind: fillItem, x: 0, y: 0, w: pageW, h: stripH, color: c.accent})
	}
}

// room starts a new page when h more millimetres do not fit.
func (c *composer) room(h float64) bool {
	if c.y+h <= bodyBottom {
		return false
	}
	c.newPage()
	return true
}

// lineH is the height of a line of text at size points.
func lineH(size float64) float64 { return size * 0.3528 * 1.4 }

func (c *composer) width(s string, bold bool, size float64) float64 {
	style := ""
	if bold {
		style = "B"
	}
	c.pdf.SetFont(family, style, size)
	return c.pdf.GetStringWidth(s)
}

// text adds a line at (x, y) and returns where the next line starts.
func (c *composer) text(x, y, w float64, s string, bold bool, size float64, color rgb, align string) float64 {
	h := lineH(size)
	if align == "" {
		align = "L"
	}
	c.add(item{kind: textItem, x: x, y: y, w: w, h: h, text: s, bold: bold, size: size, color: color, align: align})
	return y + h
}

func (c *composer) rule(x, y, w, lineW float64, color rgb) {
	c.add(item{kind: ruleItem, x: x, y: y, w: w, lineW: lineW, color: color})
}

// wrap breaks text into lines no wider than width, at spaces; a word
// wider than the line gets a line of its own.
func (c *composer) wrap(text string, width float64, bold bool, size float64) []string {
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			next := word
			if line != "" {
				next = line + " " + word
			}
			if line != "" && c.width(next, bold, size) > width {
				lines = append(lines, line)
				line = word
				continue
			}
			line = next
		}
		lines = append(lines, line)
	}
	return lines
}

// head: the logo, the shop's details, the customer's address in the
// window and the title.
func (c *composer) head() {
	addressX, senderX := margin, senderRightX
	if c.l.AddressSide == layouts.Right {
		addressX, senderX = rightWindowX, margin
	}
	logoBottom, logoX, logoW := 0.0, -1.0, 0.0
	if c.l.Logo != nil {
		if pw, ph, ok := c.logo(c.l.Logo); ok {
			maxW, maxH := logoBox(c.l.LogoSize)
			scale := min(maxW/pw, maxH/ph)
			w, h := pw*scale, ph*scale
			x := margin
			switch c.l.LogoSide {
			case layouts.Right:
				x = pageW - margin - w
			case layouts.Center:
				x = (pageW - w) / 2
			}
			c.add(item{kind: imageItem, x: x, y: top, w: w, h: h})
			logoBottom, logoX, logoW = top+h, x, w
		}
	}

	senderEnd := c.sender(senderX, logoBottom, logoX, logoW)
	addressEnd := c.recipient(addressX)

	c.y = max(senderEnd+8, addressEnd+12, titleMinTop)
	titleSize := c.size * 2.1
	if c.l.Style == layouts.StyleCompact {
		titleSize = c.size * 1.9
	}
	title := c.lb.title(c.d.Kind)
	if c.d.Number != "" {
		title += " " + c.d.Number
	}
	color := inkColor
	if c.l.Style == layouts.StyleModern {
		color = c.accent
	}
	end := c.text(margin, c.y, inner, title, true, titleSize, color, "L")
	if c.d.Draft {
		c.text(margin, c.y, inner, c.lb.draft, true, c.size+1.5, draftColor, "R")
	}
	c.y = end + 2.5
}

// sender writes the shop's details in their column, under a logo on the
// same side; it returns where they end.
func (c *composer) sender(x, logoBottom, logoX, logoW float64) float64 {
	y := top
	if logoBottom > 0 && logoX < x+senderW && logoX+logoW > x {
		y = logoBottom + 4
	}
	s := c.d.Sender
	small := c.size - 0.5
	name := firstNonEmpty(s.Name, s.LegalName)
	y = c.text(x, y, senderW, name, true, c.size, inkColor, "")
	if s.LegalName != "" && s.LegalName != name {
		y = c.text(x, y, senderW, s.LegalName, false, small, inkColor, "")
	}
	group := func(lines ...string) {
		first := true
		for _, line := range lines {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			if first {
				y += 1.5
				first = false
			}
			y = c.text(x, y, senderW, line, false, small, mutedColor, "")
		}
	}
	group(s.Lines...)
	shown := func(d layouts.SenderDetail, label, v string) string {
		if strings.TrimSpace(v) == "" || !c.l.ShowsDetail(d) {
			return ""
		}
		return strings.TrimSpace(label + " " + v)
	}
	group(shown(layouts.DetailEmail, "", s.Email), shown(layouts.DetailPhone, "", s.Phone), shown(layouts.DetailWebsite, "", s.Website))
	group(shown(layouts.DetailCoC, c.lb.coc, s.ChamberOfCommerce), shown(layouts.DetailVAT, c.lb.vatNumber, s.VATNumber),
		shown(layouts.DetailIBAN, c.lb.iban, s.IBAN), shown(layouts.DetailBIC, c.lb.bic, s.BIC))
	return y
}

// recipient writes the customer's address in the window; it returns where
// it ends.
func (c *composer) recipient(x float64) float64 {
	r := c.d.Recipient
	y := windowTop
	lines := append([]string{r.Name}, r.Lines...)
	if r.VATNumber != "" {
		lines = append(lines, c.lb.vatNumber+" "+r.VATNumber)
	}
	for _, line := range lines {
		for _, part := range c.wrap(line, windowW, false, c.size+0.5) {
			y = c.text(x, y, windowW, part, false, c.size+0.5, inkColor, "")
		}
	}
	return y
}

// facts: the dates and references in a row under a heavy rule, each label
// above its value, four to a row.
func (c *composer) facts() {
	type fact struct{ label, value string }
	var facts []fact
	add := func(f layouts.Fact, label, value string) {
		if value != "" && (f == "" || c.l.ShowsFact(f)) {
			facts = append(facts, fact{label, value})
		}
	}
	add("", c.lb.dateOf(c.d.Kind), documents.Date(c.d.Date))
	if c.d.Payable {
		add(layouts.FactDueDate, c.lb.dueDate, documents.Date(c.d.DueDate))
	}
	add(layouts.FactValidUntil, c.lb.validUntil, documents.Date(c.d.ValidUntil))
	add(layouts.FactCredits, c.lb.credits, c.d.CreditsNumber)
	add(layouts.FactReference, c.lb.reference, c.d.Reference)
	for _, f := range c.d.Fields {
		add("", f.Label, f.Value)
	}
	if len(facts) == 0 {
		return
	}
	c.rule(margin, c.y, inner, 0.7, c.strong)
	const perRow = 4
	cellW := inner / perRow
	labelSize := c.size - 1.5
	for start := 0; start < len(facts); start += perRow {
		rowTop := c.y + 2.2
		end := rowTop
		for i, f := range facts[start:min(start+perRow, len(facts))] {
			x := margin + float64(i)*cellW
			pad := 0.0
			if i > 0 {
				pad = 3
				c.add(item{kind: ruleItem, x: x, y: rowTop - 0.5, h: lineH(labelSize) + lineH(c.size) + 1, lineW: 0.2, color: hairColor})
			}
			y := c.text(x+pad, rowTop, cellW-pad-1, f.label, false, labelSize, mutedColor, "")
			end = c.text(x+pad, y+0.3, cellW-pad-1, f.value, false, c.size, inkColor, "")
		}
		c.y = end + 2.2
		c.rule(margin, c.y, inner, 0.2, hairColor)
	}
	c.y += 9
}

// colW: description, quantity, unit price, VAT, amount.
var colW = [5]float64{inner - 18 - 26 - 14 - 28, 18, 26, 14, 28}

func (c *composer) tableHeader() {
	heads := []string{c.lb.description, c.lb.quantity, c.lb.unitPrice, c.lb.vat, c.lb.amount}
	x := margin
	size := c.size - 0.5
	for i, h := range heads {
		align := "R"
		if i == 0 {
			align = "L"
		}
		c.text(x, c.y, colW[i], h, true, size, c.strong, align)
		x += colW[i]
	}
	c.y += lineH(size) + 1.5
	c.rule(margin, c.y, inner, 0.5, c.strong)
}

func (c *composer) table() {
	c.room(30)
	c.tableHeader()
	pad := 1.8
	if c.l.Style == layouts.StyleCompact {
		pad = 1.1
	}
	lh := lineH(c.size)
	for n, l := range c.d.Lines {
		description := l.Description
		switch {
		case l.Shipping:
			description = c.lb.shipping
		case l.Fee:
			description = c.lb.fee
		}
		desc := c.wrap(description, colW[0]-3, false, c.size)
		h := float64(len(desc))*lh + 2*pad
		if c.room(h) {
			c.tableHeader()
		}
		y := c.y + pad
		for i, line := range desc {
			c.text(margin, y+float64(i)*lh, colW[0]-3, line, false, c.size, inkColor, "")
		}
		x := margin + colW[0]
		cells := []string{quantity(l.QuantityMilli, c.d.Language), unitPrice(l, c.d.Currency, c.d.Language),
			rate(l.VATRateBasisPoints, c.d.Language), documents.Money(l.AmountMinor, c.d.Currency, c.d.Language)}
		for i, cell := range cells {
			c.text(x, y, colW[i+1], cell, false, c.size, inkColor, "R")
			x += colW[i+1]
		}
		c.y += h
		if n == len(c.d.Lines)-1 {
			c.rule(margin, c.y, inner, 0.5, c.strong)
		} else {
			c.rule(margin, c.y, inner, 0.15, hairColor)
		}
	}
	if c.d.Discount > 0 {
		small := c.size - 1
		c.y += 1.5
		c.y = c.text(margin, c.y, inner, fmt.Sprintf(c.lb.discountIncl, documents.Money(c.d.Discount, c.d.Currency, c.d.Language)), false, small, mutedColor, "R")
	}
	c.y += 4
}

// totals: subtotal and VAT per rate, then the total on a band tinted with
// the accent colour.
func (c *composer) totals() {
	const labelW, valueW = 54.0, 30.0
	x := pageW - margin - labelW - valueW
	lh := lineH(c.size)
	big := c.size + 1.5
	c.room(float64(len(c.d.ByRate)+1)*lh + lineH(big) + 6)
	m := func(v int64) string { return documents.Money(v, c.d.Currency, c.d.Language) }
	row := func(label, value string) {
		c.text(x+3, c.y, labelW-3, label, false, c.size, mutedColor, "")
		c.y = c.text(x+labelW, c.y, valueW-3, value, false, c.size, inkColor, "R")
	}
	row(c.lb.subtotal, m(c.d.Net))
	for _, r := range c.d.ByRate {
		row(fmt.Sprintf(c.lb.vatOn, rate(r.RateBasisPoints, c.d.Language), m(r.Net)), m(r.VAT))
	}
	c.y += 1.5
	bandH := lineH(big) + 3
	c.add(item{kind: fillItem, x: x, y: c.y, w: labelW + valueW, h: bandH, color: tint(c.accent)})
	c.text(x+3, c.y+1.5, labelW-3, c.lb.total, true, big, inkColor, "")
	c.text(x+labelW, c.y+1.5, valueW-3, m(c.d.Gross), true, big, inkColor, "R")
	c.y += bandH + 8
}

// closing: notes, how to pay (the workflow's payment text), the quote's
// validity and VAT remarks.
func (c *composer) closing() {
	var paras []string
	if c.d.Notes != "" {
		paras = append(paras, c.d.Notes)
	}
	s := c.d.Sender
	if c.d.Payable && c.d.PaymentText != "" && c.l.ShowsPaymentText() {
		paras = append(paras, c.d.PaymentText)
	}
	if c.d.Kind == documents.KindQuote && c.d.ValidUntil != nil {
		paras = append(paras, fmt.Sprintf(c.lb.quoteValid, documents.Date(c.d.ValidUntil)))
	}
	if c.d.PricesIncludeTax {
		paras = append(paras, c.lb.pricesInclVAT)
	}
	if s.SmallBusinessScheme {
		paras = append(paras, c.lb.kor)
	}
	lh := lineH(c.size)
	// The payment code stands at the right; the text runs beside it.
	qrBottom := 0.0
	if payload, ok := documents.EPCPayload(c.d); ok && c.l.ShowPaymentQR {
		small := c.size - 1.5
		c.room(qrSize + lineH(small) + 2)
		x := pageW - margin - qrSize
		c.add(item{kind: qrItem, x: x, y: c.y, w: qrSize, h: qrSize, text: payload})
		qrBottom = c.text(x-4, c.y+qrSize+0.5, qrSize+8, c.lb.scanToPay, false, small, mutedColor, "C")
	}
	for _, para := range paras {
		for _, line := range c.wrapBeside(para, qrBottom) {
			if c.room(lh) {
				qrBottom = 0
			}
			width := inner
			if c.y < qrBottom {
				width = inner - qrSize - 6
			}
			c.y = c.text(margin, c.y, width, line, false, c.size, inkColor, "")
		}
		c.y += 2
	}
	c.y = max(c.y, qrBottom+2)
}

// qrSize is the payment code's width and height, in millimetres.
const qrSize = 26.0

// wrapBeside wraps a paragraph narrower while its lines run beside the
// payment code (above qrBottom), and full width below it.
func (c *composer) wrapBeside(para string, qrBottom float64) []string {
	lh := lineH(c.size)
	y := c.y
	var out []string
	for _, piece := range strings.Split(para, "\n") {
		lines := c.wrap(piece, inner, false, c.size)
		if y < qrBottom {
			narrow := c.wrap(piece, inner-qrSize-6, false, c.size)
			beside := int(math.Ceil((qrBottom - y) / lh))
			lines = narrow
			if beside < len(narrow) {
				lines = append(narrow[:beside:beside], c.wrap(strings.Join(narrow[beside:], " "), inner, false, c.size)...)
			}
		}
		out = append(out, lines...)
		y += float64(len(lines)) * lh
	}
	return out
}

// footer: the layout's own text and the page number, under a thin rule.
func (c *composer) footer(i int) {
	page := c.pages[i]
	defer func() { c.pages[i] = page }()
	size := c.size - 1.5
	lh := lineH(size)
	add := func(it item) { page = append(page, it) }
	add(item{kind: ruleItem, x: margin, y: footerRule, w: inner, lineW: 0.2, color: hairColor})
	const pageNoW = 34.0
	y := footerRule + 2
	if c.l.Footer != "" {
		for _, line := range c.wrap(c.l.Footer, inner-pageNoW-4, false, size) {
			if y+lh > pageH-4 {
				break
			}
			add(item{kind: textItem, x: margin, y: y, w: inner - pageNoW - 4, h: lh, text: line, size: size, color: mutedColor, align: "L"})
			y += lh
		}
	}
	add(item{kind: textItem, x: pageW - margin - pageNoW, y: footerRule + 2, w: pageNoW, h: lh,
		text: fmt.Sprintf(c.lb.page, i+1, len(c.pages)), size: size, color: mutedColor, align: "R"})
}

// tint is the colour mixed with much white: a band text stays readable on.
func tint(c rgb) rgb {
	var out rgb
	for i, v := range c {
		out[i] = v + (255-v)*86/100
	}
	return out
}

// unitPrice is a line's unit price as printed: to the cent, or with up to
// 4 decimals when it is not whole cents (documents.Line.UnitPriceE4).
func unitPrice(l documents.Line, currency, lang string) string {
	if l.UnitPriceE4 != 0 {
		return documents.MoneyE4(l.UnitPriceE4, currency, lang)
	}
	return documents.Money(l.UnitPriceMinor, currency, lang)
}
