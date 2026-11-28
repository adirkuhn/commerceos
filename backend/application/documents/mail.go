package documents

import (
	"context"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// mailWords are the email an invoice goes out with when nobody writes one
// (a recurring invoice sent by itself), in the invoice's language.
var mailWords = map[string]struct{ subject, greeting, body, closing string }{
	"en":    {"Invoice %s from %s", "Hello,", "Please find attached invoice %s for %s. We'd appreciate payment by %s.", "Kind regards,\n%s"},
	"nl":    {"Factuur %s van %s", "Hallo,", "In de bijlage vind je factuur %s van %s. Graag ontvangen we de betaling voor %s.", "Met vriendelijke groet,\n%s"},
	"pt-BR": {"Fatura %s de %s", "Olá,", "Segue em anexo a fatura %s de %s. Agradecemos o pagamento até %s.", "Atenciosamente,\n%s"},
}

// defaultInvoiceMail is the subject and message for d, sent by itself.
func defaultInvoiceMail(d documents.Document, total string) (string, string) {
	w, ok := mailWords[d.Language]
	if !ok {
		w = mailWords["en"]
	}
	due := ""
	if d.DueDate != nil {
		due = d.DueDate.Format("02-01-2006")
	}
	message := strings.Join([]string{w.greeting, fmt.Sprintf(w.body, d.Number, total, due), fmt.Sprintf(w.closing, d.Sender.Name)}, "\n\n")
	return fmt.Sprintf(w.subject, d.Number, d.Sender.Name), message
}

// SendInvoiceByItself emails an issued invoice to its billing address
// with the default text -- a recurring invoice set to send by itself.
func (s *Service) SendInvoiceByItself(ctx context.Context, id string) error {
	d, layoutID, err := s.invoiceDocument(ctx, id)
	if err != nil {
		return fmt.Errorf("sendInvoiceByItself: %w", err)
	}
	if d.Draft {
		return fmt.Errorf("sendInvoiceByItself: %w", invoices.ErrNotIssued)
	}
	subject, message := defaultInvoiceMail(d, plainMoney(d.Gross, d.Currency, d.Language))
	msg, err := checkSend(SendInput{To: d.RecipientEmail, Subject: subject, Message: message})
	if err != nil {
		return fmt.Errorf("sendInvoiceByItself: %w", err)
	}
	if err := s.send(ctx, d, layoutID, msg); err != nil {
		return fmt.Errorf("sendInvoiceByItself: %w", err)
	}
	return s.record(ctx, events.InvoiceSent, id, d.Number)
}

// plainMoney is an amount for an email's text: "EUR 30,25" in Dutch.
func plainMoney(minor int64, currency, lang string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	sep := ","
	if lang == "en" {
		sep = "."
	}
	return fmt.Sprintf("%s%s %d%s%02d", sign, currency, minor/100, sep, minor%100)
}
