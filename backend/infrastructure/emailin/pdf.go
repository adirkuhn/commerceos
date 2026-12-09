package emailin

import (
	"bytes"
	"strings"

	"github.com/go-pdf/fpdf"

	"github.com/adirkuhn/commerceos/domain/emailin"
)

// BodyPDF prints a mail without documents on A4 -- who sent it, when, its
// subject, then its text -- so a receipt sent as a plain email is kept as
// a document too.
func BodyPDF(m emailin.Message) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(20, 20, 20)
	pdf.SetAutoPageBreak(true, 20)
	pdf.SetCreator("CommerceOS", true)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.AddPage()

	head := [][2]string{{"From", m.From}, {"Subject", m.Subject}}
	if !m.Date.IsZero() {
		head = append(head, [2]string{"Date", m.Date.Format("2006-01-02 15:04")})
	}
	for _, h := range head {
		pdf.SetFont("Helvetica", "B", 9)
		pdf.CellFormat(20, 5, tr(h[0]), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 9)
		pdf.MultiCell(0, 5, tr(h[1]), "", "L", false)
	}
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "", 10)
	text := strings.TrimSpace(strings.ReplaceAll(m.Text, "\r\n", "\n"))
	if text == "" {
		text = "(no text)"
	}
	pdf.MultiCell(0, 5, tr(text), "", "L", false)

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
