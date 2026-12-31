package documents

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func emailInvoice() Document {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	return Document{Kind: KindInvoice, Language: "en", Number: "2026-0042", Date: &day, DueDate: &day, Currency: "EUR",
		Gross: 1493, Unpaid: 1493, Payable: true, Sender: Sender{Party: Party{Name: "Shop"}, Email: "hi@shop.example", IBAN: "NL91ABNA0417164300"},
		Recipient: Party{Name: "Ana Souza"}, CustomerFirstName: "Ana", OrderNumber: "4512"}
}

func TestEmailValues_NameTheOrderAndTheFirstName(t *testing.T) {
	v := EmailValues(emailInvoice())
	assert.Equal(t, "4512", v["order_number"])
	assert.Equal(t, "Ana", v["customer_first_name"])
	assert.Equal(t, "2026-0042", v["invoice_number"])
	assert.Equal(t, "Shop", v["store_name"], "as the invoice goes out")
	assert.Equal(t, "hi@shop.example", v["store_email"])
	assert.NotContains(t, v, "store_phone", "the sender has none: the shop's own stays")
	assert.Equal(t, PaymentValues(emailInvoice())["unpaid"], v["unpaid"])

	d := emailInvoice()
	d.OrderNumber, d.CustomerFirstName = "", ""
	v = EmailValues(d)
	assert.Equal(t, "", v["order_number"], "none: the text names the invoice, never an empty #")
	assert.Equal(t, "", v["customer_first_name"])
}

func TestEmailPlaceholders_KeepTheWorkflowPlaceholders(t *testing.T) {
	d := emailInvoice()
	d.OrderNumber = ""
	v := EmailPlaceholders(d)
	assert.Equal(t, "{unpaid}", v["unpaid"], "filled when it goes out")
	assert.Equal(t, "{customer_first_name}", v["customer_first_name"])
	assert.Equal(t, "", v["order_number"], "empty stays empty")
	assert.Equal(t, "{company}", v["store_name"], "the same text whether the shop's name is set or not")

	d.Sender.Name = ""
	assert.Equal(t, "{company}", EmailPlaceholders(d)["store_name"])
}

func TestEmailValues_CreditNote(t *testing.T) {
	d := emailInvoice()
	d.Kind, d.Number, d.CreditsNumber, d.Gross, d.Payable = KindCreditNote, "2026-0043", "2026-0042", -499, false
	v := EmailPlaceholders(d)
	assert.Equal(t, "2026-0043", v["credit_note_number"])
	assert.Equal(t, "2026-0042", v["credited_invoice_number"])
	assert.Equal(t, Money(499, "EUR", "en"), v["amount"], "the amount credited")
}

// #409 phase 2: a quote's and an order confirmation's Message Center
// values.
func TestEmailValues_QuoteAndOrder(t *testing.T) {
	d := emailInvoice()
	d.Kind, d.Number, d.OrderNumber = KindQuote, "Q-0007", ""
	until := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	d.ValidUntil = &until

	q := EmailValues(d)
	assert.Equal(t, "Q-0007", q["quote_number"])
	assert.Equal(t, Date(d.Date), q["quote_date"])
	assert.Equal(t, Date(&until), q["valid_until"])
	assert.Equal(t, Money(1493, "EUR", "en"), q["amount"])
	assert.Equal(t, "Ana", q["customer_first_name"])
	assert.Equal(t, "Ana Souza", q["customer_name"])
	assert.Equal(t, "Shop", q["store_name"])
	assert.NotContains(t, q, "payment_reference", "a quote asks for no payment")

	d.ValidUntil = nil
	assert.Equal(t, "", EmailValues(d)["valid_until"], "no end date: the text leaves it out")

	d.Kind, d.Number, d.OrderNumber = KindOrder, "1001", "CO-1001"
	o := EmailValues(d)
	assert.Equal(t, "CO-1001", o["order_number"], "the number the customer knows")
	assert.Equal(t, Date(d.Date), o["order_date"])
	d.OrderNumber = ""
	assert.Equal(t, "1001", EmailValues(d)["order_number"])
}
