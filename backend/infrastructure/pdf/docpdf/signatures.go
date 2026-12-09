package docpdf

import (
	"bytes"
	"fmt"
	"image/png"

	"github.com/go-pdf/fpdf"
)

// signatureLabels are the signatures page's words, per document language.
type signatureLabels struct {
	title, intro, shop, customer, email, signedAt, ip, browser string
}

var signatureWords = map[string]signatureLabels{
	"en": {title: "Signatures", intro: "Quote %s was accepted online. The signatures and what was recorded of each signing:",
		shop: "For %s", customer: "Accepted by", email: "Email", signedAt: "Signed (UTC)", ip: "IP address", browser: "Browser"},
	"nl": {title: "Handtekeningen", intro: "Offerte %s is online geaccepteerd. De handtekeningen en wat bij elke ondertekening is vastgelegd:",
		shop: "Namens %s", customer: "Geaccepteerd door", email: "E-mail", signedAt: "Ondertekend (UTC)", ip: "IP-adres", browser: "Browser"},
	"pt-BR": {title: "Assinaturas", intro: "O orçamento %s foi aceito online. As assinaturas e o que foi registrado de cada uma:",
		shop: "Por %s", customer: "Aceito por", email: "E-mail", signedAt: "Assinado (UTC)", ip: "Endereço IP", browser: "Navegador"},
}

func signatureLabelsFor(lang string) signatureLabels {
	if l, ok := signatureWords[lang]; ok {
		return l
	}
	return signatureWords["en"]
}

const (
	sigBoxW = 70.0
	sigBoxH = 28.0
)

// signatures closes a signed document with a page of its signatures.
func (c *composer) signatures() {
	if len(c.d.Signatures) == 0 {
		return
	}
	lb := signatureLabelsFor(c.d.Language)
	c.newPage()
	c.y = top + 8
	c.y = c.text(margin, c.y, inner, lb.title, true, c.size+5, c.strong, "") + 3
	for _, line := range c.wrap(fmt.Sprintf(lb.intro, c.d.Number), inner, false, c.size) {
		c.y = c.text(margin, c.y, inner, line, false, c.size, inkColor, "")
	}
	c.y += 6
	small := c.size - 1
	for i, s := range c.d.Signatures {
		c.room(sigBoxH + 6*lineH(small) + 10)
		heading := lb.customer
		if s.Shop {
			heading = fmt.Sprintf(lb.shop, firstNonEmpty(c.d.Sender.Name, c.d.Sender.LegalName))
		}
		c.y = c.text(margin, c.y, inner, heading, true, c.size, inkColor, "") + 1
		c.add(item{kind: signatureItem, x: margin, y: c.y, w: sigBoxW, h: sigBoxH, sig: i})
		c.rule(margin, c.y+sigBoxH, sigBoxW, 0.3, hairColor)
		y := c.y + sigBoxH + 1.5
		y = c.text(margin, y, inner, s.Name, true, c.size, inkColor, "")
		facts := [][2]string{{lb.email, s.Email}, {lb.signedAt, s.SignedAt.UTC().Format("2006-01-02 15:04:05")}, {lb.ip, s.IP}, {lb.browser, s.UserAgent}}
		for _, f := range facts {
			if f[1] == "" {
				continue
			}
			for j, line := range c.wrap(f[1], inner-34, false, small) {
				if j == 0 {
					c.text(margin, y, 32, f[0], false, small, mutedColor, "")
				}
				y = c.text(margin+34, y, inner-34, line, false, small, inkColor, "")
			}
		}
		c.y = y + 8
	}
}

// registerSignatures loads each drawn signature into the PDF; one that
// cannot be read is left blank.
func registerSignatures(pdf *fpdf.Fpdf, sigs [][]byte) []string {
	names := make([]string, len(sigs))
	for i, data := range sigs {
		name := fmt.Sprintf("signature-%d", i)
		if info := pdf.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(data)); info == nil || pdf.Err() {
			pdf.ClearError()
			continue
		}
		names[i] = name
	}
	return names
}

// paintSignature draws a signature inside its box, keeping its shape.
func paintSignature(pdf *fpdf.Fpdf, it item, name string, data []byte) {
	if name == "" {
		return
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return
	}
	w, h := it.w, it.w*float64(cfg.Height)/float64(cfg.Width)
	if h > it.h {
		h, w = it.h, it.h*float64(cfg.Width)/float64(cfg.Height)
	}
	pdf.ImageOptions(name, it.x, it.y+(it.h-h), w, h, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
}
