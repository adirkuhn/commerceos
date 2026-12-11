package docpdf

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
	"github.com/boombuler/barcode/code128"

	"github.com/adirkuhn/commerceos/domain/layouts"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

// A6 portrait, in mm: what label printers take.
const (
	labelW, labelH = 105.0, 148.0
	labelMargin    = 5.0
)

// deliveryWords are an own-delivery label's printed words, per language.
type deliveryWords struct {
	frozen, presence, delivery, notBooked, order, from string
	weekdays                                          [7]string
}

var deliveryWordsByLanguage = map[string]deliveryWords{
	"en": {frozen: "FROZEN – KEEP FROZEN", presence: "Someone must be present to receive this delivery.", delivery: "Delivery",
		notBooked: "Appointment not booked yet", order: "Order", from: "From",
		weekdays: [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}},
	"nl": {frozen: "DIEPVRIES – BEVROREN HOUDEN", presence: "Er moet iemand aanwezig zijn om deze levering aan te nemen.", delivery: "Bezorging",
		notBooked: "Afspraak nog niet gemaakt", order: "Bestelling", from: "Van",
		weekdays: [7]string{"zondag", "maandag", "dinsdag", "woensdag", "donderdag", "vrijdag", "zaterdag"}},
	"pt-BR": {frozen: "CONGELADO – MANTER CONGELADO", presence: "Alguém precisa estar presente para receber esta entrega.", delivery: "Entrega",
		notBooked: "Agendamento ainda não feito", order: "Pedido", from: "De",
		weekdays: [7]string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"}},
}

func deliveryWordsFor(lang string) deliveryWords {
	if w, ok := deliveryWordsByLanguage[lang]; ok {
		return w
	}
	return deliveryWordsByLanguage["en"]
}

// DeliveryLabelRenderer draws own-delivery labels.
type DeliveryLabelRenderer struct{}

var _ shippingDomain.OwnDeliveryLabelRenderer = DeliveryLabelRenderer{}

// RenderOwnDeliveryLabel is one A6 page: the frozen band, the delivery
// appointment large, the recipient, the presence note, the order number,
// a Code128 barcode and the sender.
func (DeliveryLabelRenderer) RenderOwnDeliveryLabel(l shippingDomain.OwnDeliveryLabel) ([]byte, error) {
	pdf, err := withFonts(fpdf.NewCustom(&fpdf.InitType{OrientationStr: "P", UnitStr: "mm", Size: fpdf.SizeType{Wd: labelW, Ht: labelH}}), faces[layouts.FontSans])
	if err != nil {
		return nil, err
	}
	w := deliveryWordsFor(l.Language)
	inner := labelW - 2*labelMargin
	pdf.AddPage()

	// Frozen band.
	pdf.SetFillColor(0, 0, 0)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont(family, "B", 14)
	pdf.SetXY(0, 0)
	pdf.CellFormat(labelW, 13, w.frozen, "", 1, "CM", true, 0, "")
	pdf.SetTextColor(0, 0, 0)

	// Delivery appointment.
	y := 17.0
	pdf.SetFont(family, "", 8)
	pdf.SetXY(labelMargin, y)
	pdf.CellFormat(inner, 4, strings.ToUpper(w.delivery), "", 1, "L", false, 0, "")
	pdf.SetFont(family, "B", 15)
	pdf.SetX(labelMargin)
	if l.DeliveryDate.IsZero() {
		pdf.CellFormat(inner, 8, w.notBooked, "", 1, "L", false, 0, "")
	} else {
		day := fmt.Sprintf("%s %s", w.weekdays[l.DeliveryDate.Weekday()], l.DeliveryDate.Format("02-01-2006"))
		pdf.CellFormat(inner, 8, day, "", 1, "L", false, 0, "")
		if l.SlotStart != "" {
			pdf.SetX(labelMargin)
			pdf.CellFormat(inner, 7, l.SlotStart+" – "+l.SlotEnd, "", 1, "L", false, 0, "")
		}
	}
	y = pdf.GetY() + 2
	pdf.Line(labelMargin, y, labelW-labelMargin, y)

	// Recipient.
	pdf.SetXY(labelMargin, y+3)
	pdf.SetFont(family, "B", 13)
	pdf.MultiCell(inner, 6, l.RecipientName, "", "L", false)
	pdf.SetFont(family, "", 11)
	for _, line := range l.RecipientLines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		pdf.SetX(labelMargin)
		pdf.MultiCell(inner, 5.2, line, "", "L", false)
	}
	if l.RecipientPhone != "" {
		pdf.SetX(labelMargin)
		pdf.SetFont(family, "B", 11)
		pdf.CellFormat(inner, 6, l.RecipientPhone, "", 1, "L", false, 0, "")
	}

	// Presence note.
	pdf.SetXY(labelMargin, pdf.GetY()+2)
	pdf.SetFont(family, "B", 9)
	pdf.MultiCell(inner, 4.5, w.presence, "1", "C", false)

	// Order number and barcode, kept to the bottom above the sender.
	pdf.SetFont(family, "B", 11)
	pdf.SetXY(labelMargin, 103)
	pdf.CellFormat(inner, 6, fmt.Sprintf("%s #%s", w.order, l.OrderNumber), "", 1, "L", false, 0, "")
	if err := drawCode128(pdf, l.Barcode, labelMargin, 110, inner, 16); err != nil {
		return nil, err
	}
	pdf.SetFont(family, "", 9)
	pdf.SetXY(labelMargin, 127)
	pdf.CellFormat(inner, 4, l.Barcode, "", 1, "C", false, 0, "")

	// Sender.
	pdf.Line(labelMargin, 133, labelW-labelMargin, 133)
	pdf.SetFont(family, "", 7)
	pdf.SetXY(labelMargin, 134.5)
	pdf.MultiCell(inner, 3.2, w.from+": "+strings.Join(nonBlank(l.SenderLines), ", "), "", "L", false)

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("docpdf: delivery label: %w", err)
	}
	return buf.Bytes(), nil
}

// drawCode128 draws code as Code128 bars filling w×h at x,y.
func drawCode128(pdf *fpdf.Fpdf, code string, x, y, w, h float64) error {
	bc, err := code128.Encode(code)
	if err != nil {
		return fmt.Errorf("docpdf: barcode %q: %w", code, err)
	}
	modules := bc.Bounds().Dx()
	unit := w / float64(modules)
	pdf.SetFillColor(0, 0, 0)
	for i := 0; i < modules; {
		if r, _, _, _ := bc.At(i, 0).RGBA(); r != 0 {
			i++
			continue
		}
		start := i
		for i < modules {
			if r, _, _, _ := bc.At(i, 0).RGBA(); r != 0 {
				break
			}
			i++
		}
		pdf.Rect(x+float64(start)*unit, y, float64(i-start)*unit, h, "F")
	}
	return nil
}

func nonBlank(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, s := range lines {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
