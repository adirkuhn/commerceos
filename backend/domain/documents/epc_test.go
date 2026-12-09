package documents_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
)

func payable() documents.Document {
	due := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	return documents.Document{
		Kind: documents.KindInvoice, Number: "2026-0001", PaymentReference: "RF3120260001", Payable: true, Currency: "EUR", Gross: 3025, DueDate: &due,
		Sender: documents.Sender{Party: documents.Party{Name: "Example Shop"}, LegalName: "Example Shop B.V.",
			IBAN: "NL91 ABNA 0417 1643 00", BIC: "ABNANL2A"},
	}
}

func TestEPCPayload(t *testing.T) {
	got, ok := documents.EPCPayload(payable())

	assert.True(t, ok)
	assert.Equal(t, strings.Join([]string{"BCD", "002", "1", "SCT", "ABNANL2A", "Example Shop B.V.", "NL91ABNA0417164300", "EUR30.25", "", "RF3120260001", ""}, "\n"), got,
		"an RF reference goes in the structured field, so the bank checks it")
}

func TestEPCPayload_plainReferenceAsText(t *testing.T) {
	d := payable()
	d.PaymentReference = "1234567890123456789012"

	got, ok := documents.EPCPayload(d)

	assert.True(t, ok)
	assert.True(t, strings.HasSuffix(got, "\nEUR30.25\n\n\n1234567890123456789012"), got)
}

func TestEPCPayload_holderAndNoBIC(t *testing.T) {
	d := payable()
	d.Sender.BIC, d.Sender.BankAccountName = "", "Jan Voorbeeld"

	got, ok := documents.EPCPayload(d)

	assert.True(t, ok)
	assert.Contains(t, got, "\nSCT\n\nJan Voorbeeld\n", "the BIC is optional; the account holder's name comes first")
}

func TestEPCPayload_onlyForWhatCanBePaid(t *testing.T) {
	cases := map[string]func(*documents.Document){
		"draft":       func(d *documents.Document) { d.Draft = true },
		"not payable": func(d *documents.Document) { d.Payable = false },
		"no IBAN":     func(d *documents.Document) { d.Sender.IBAN = " " },
		"not euro":    func(d *documents.Document) { d.Currency = "USD" },
		"nothing due": func(d *documents.Document) { d.Gross = 0 },
		"no name":     func(d *documents.Document) { d.Sender.LegalName, d.Sender.Name = "", "" },
		"too much":    func(d *documents.Document) { d.Gross = 100_000_000_000 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			d := payable()
			change(&d)
			_, ok := documents.EPCPayload(d)
			assert.False(t, ok)
		})
	}
}

func TestEPCPayload_longNameIsCut(t *testing.T) {
	d := payable()
	d.Sender.LegalName = strings.Repeat("é", 80)

	got, _ := documents.EPCPayload(d)

	assert.Contains(t, got, "\n"+strings.Repeat("é", 70)+"\n")
}
