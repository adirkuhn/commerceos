package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/settings"
)

var day = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)

func profile() settings.CompanyProfile {
	return settings.CompanyProfile{LegalName: "Example Shop B.V.", TradingName: "Example Shop", VATNumber: "NL123456782B01", ChamberOfCommerce: "12345678",
		Email: "shop@example.com", Phone: "+31 20 000 0000", Website: "example.com", IBAN: "NL91ABNA0417164300", BIC: "ABNANL2A",
		Address: settings.CompanyAddress{Street: "Hoofdstraat", HouseNumber: "1", PostalCode: "1234 AB", City: "Utrecht", Country: "NL"}}
}

func TestSenderFrom(t *testing.T) {
	s := documents.SenderFrom(profile())

	assert.Equal(t, "Example Shop", s.Name, "the trading name is how the shop is known")
	assert.Equal(t, "Example Shop B.V.", s.LegalName)
	assert.Equal(t, []string{"Hoofdstraat 1", "1234 AB Utrecht"}, s.Lines)
	assert.Equal(t, "NL91ABNA0417164300", s.IBAN)
	assert.Equal(t, "12345678", s.ChamberOfCommerce)

	p := profile()
	p.TradingName = ""
	assert.Equal(t, "Example Shop B.V.", documents.SenderFrom(p).Name)
}

func TestFromInvoice(t *testing.T) {
	due := day.AddDate(0, 0, 14)
	inv := invoices.Invoice{Number: "2026-0001", Status: invoices.Issued, Language: "nl", Currency: "EUR", Reference: "PO-7",
		IssueDate: &day, DueDate: &due, Notes: "Thank you",
		BillTo: invoices.BillTo{Name: "Beispiel GmbH", Attention: "Jan Voorbeeld", Address1: "Marktplatz 2", Postcode: "10115", City: "Berlin", Country: "DE", VATNumber: "DE123456789"},
		Lines: []invoices.Line{
			{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATRateBasisPoints: 2100},
			{Description: "Delivery", QuantityMilli: 1000, UnitPriceMinor: 500, VATRateBasisPoints: 900},
		}}

	d := documents.FromInvoice(inv, documents.SenderFrom(profile()))

	assert.Equal(t, documents.KindInvoice, d.Kind)
	assert.Equal(t, "nl", d.Language)
	assert.Equal(t, "2026-0001", d.Number)
	assert.Equal(t, &day, d.Date)
	assert.Equal(t, &due, d.DueDate)
	assert.Equal(t, "PO-7", d.Reference)
	assert.Equal(t, "Beispiel GmbH", d.Recipient.Name)
	assert.Equal(t, []string{"Jan Voorbeeld", "Marktplatz 2", "10115 Berlin", "DE"}, d.Recipient.Lines)
	assert.Equal(t, "DE123456789", d.Recipient.VATNumber)
	require.Len(t, d.Lines, 2)
	assert.Equal(t, documents.Line{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATRateBasisPoints: 2100, AmountMinor: 2500}, d.Lines[0])
	assert.Equal(t, int64(3000), d.Net)
	assert.Equal(t, int64(525+45), d.VAT)
	assert.Equal(t, int64(3570), d.Gross)
	assert.Len(t, d.ByRate, 2)
	assert.Equal(t, "Thank you", d.Notes)
	assert.True(t, d.Payable, "an invoice asks to be paid")
}

func TestFromInvoice_creditNoteAndDraft(t *testing.T) {
	credits := "inv-1"
	note := documents.FromInvoice(invoices.Invoice{Status: invoices.Issued, Number: "2026-0002", CreditsInvoiceID: &credits, CreditsNumber: "2026-0001", Language: "en"},
		documents.SenderFrom(profile()))
	assert.Equal(t, documents.KindCreditNote, note.Kind)
	assert.Equal(t, "2026-0001", note.CreditsNumber)
	assert.False(t, note.Payable)

	draft := documents.FromInvoice(invoices.Invoice{Status: invoices.Draft}, documents.SenderFrom(profile()))
	assert.True(t, draft.Draft)
	assert.Equal(t, "en", draft.Language, "no language reads as English")
}

func TestFromQuote(t *testing.T) {
	until := day.AddDate(0, 0, 14)
	q := quotes.Quote{Number: 7, ReferenceText: "Catering", QuoteDate: day, ValidUntil: &until, PricesIncludeTax: true, CurrencyCode: "EUR"}
	lines := []documents.Line{{Description: "Feijão", QuantityMilli: 10000, UnitPriceMinor: 121, VATRateBasisPoints: 2100}}
	to := documents.Party{Name: "Example Shop B.V."}

	d := documents.FromQuote(q, lines, to, "pt-BR", documents.SenderFrom(profile()))

	assert.Equal(t, documents.KindQuote, d.Kind)
	assert.Equal(t, "Q-0007", d.Number)
	assert.Equal(t, "pt-BR", d.Language)
	assert.Equal(t, &until, d.ValidUntil)
	assert.Equal(t, "Catering", d.Reference)
	assert.Equal(t, int64(1210), d.Lines[0].AmountMinor)
	assert.Equal(t, int64(1210), d.Gross)
	assert.Equal(t, int64(210), d.VAT)
	assert.False(t, d.Payable)

	q.Number = 0
	assert.True(t, documents.FromQuote(q, lines, to, "nl", documents.SenderFrom(profile())).Draft)
}
