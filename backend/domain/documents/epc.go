package documents

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// maxEPCAmount is the most a SEPA payment code can ask for: 999,999,999.99.
const maxEPCAmount = 99_999_999_999

// EPCPayload is the text of a SEPA payment QR code (the European Payments
// Council's "EPC QR code", version 002) for a document to be paid: who to
// pay, their IBAN (and BIC when known), the amount in euro and the
// payment reference: an RF reference as the structured reference banks
// check, anything else as the payment's description. Banking apps fill a
// transfer in from it. It reports false when the document cannot be paid
// that way: a draft, nothing to pay, no IBAN or name, or not in euro.
func EPCPayload(d Document) (string, bool) {
	s := d.Sender
	iban := strings.ToUpper(strings.Join(strings.Fields(s.IBAN), ""))
	name := strings.TrimSpace(firstText(s.BankAccountName, s.LegalName, s.Name))
	if !d.Payable || d.Draft || iban == "" || name == "" || d.Currency != "EUR" || d.Gross <= 0 || d.Gross > maxEPCAmount {
		return "", false
	}
	lines := []string{
		"BCD", "002", "1", "SCT",
		strings.ToUpper(strings.TrimSpace(s.BIC)),
		cut(name, 70),
		iban,
		fmt.Sprintf("EUR%d.%02d", d.Gross/100, d.Gross%100),
		"", // purpose code
		"", // structured reference
		"", // text
	}
	if ref := firstText(d.PaymentReference, d.Number); invoices.ValidRF(ref) {
		lines[9] = ref
	} else {
		lines[10] = cut(ref, 140)
	}
	return strings.Join(lines, "\n"), true
}

func firstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// cut keeps at most n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
