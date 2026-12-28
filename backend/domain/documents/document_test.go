package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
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
	assert.Equal(t, "RF3120260001", d.PaymentReference)
	assert.Equal(t, &day, d.Date)
	assert.Equal(t, &due, d.DueDate)
	assert.Equal(t, "PO-7", d.Reference)
	assert.Equal(t, "Beispiel GmbH", d.Recipient.Name)
	assert.Equal(t, []string{"Jan Voorbeeld", "Marktplatz 2", "10115 Berlin", "DE"}, d.Recipient.Lines)
	assert.Equal(t, "DE123456789", d.Recipient.VATNumber)
	require.Len(t, d.Lines, 2)
	assert.Equal(t, documents.Line{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, UnitPriceE4: 125000, VATRateBasisPoints: 2100, AmountMinor: 2500}, d.Lines[0])
	assert.Equal(t, int64(3000), d.Net)
	assert.Equal(t, int64(525+45), d.VAT)
	assert.Equal(t, int64(3570), d.Gross)
	assert.Len(t, d.ByRate, 2)
	assert.Equal(t, "Thank you", d.Notes)
	assert.True(t, d.Payable, "an invoice asks to be paid")
	assert.Equal(t, int64(3570), d.Unpaid)

	inv.Payments = []invoices.Payment{{AmountMinor: 1000}}
	assert.Equal(t, int64(2570), documents.FromInvoice(inv, documents.SenderFrom(profile())).Unpaid, "less what was paid")
}

// An invoice copied from an order prints the amounts it was charged: each
// line's, and totals that add those up (issue #116).
func TestFromInvoice_copiedFromAnOrder(t *testing.T) {
	inv := invoices.Invoice{Number: "2026-0003", Status: invoices.Issued, Language: "nl", Currency: "EUR", IssueDate: &day}
	for _, a := range [][3]int64{{5, 913, 82}, {1, 450, 40}, {1, 733, 66}} {
		l := invoices.Line{Description: "x", QuantityMilli: a[0] * 1000, VATRateBasisPoints: 900}
		l.SetCopied(a[1], a[2], false)
		inv.Lines = append(inv.Lines, l)
	}

	d := documents.FromInvoice(inv, documents.SenderFrom(profile()))

	assert.Equal(t, int64(5000), d.Lines[0].QuantityMilli)
	assert.Equal(t, int64(18300), d.Lines[0].UnitPriceE4, "1.83 per unit, to the cent (#338)")
	assert.Equal(t, int64(913), d.Lines[0].AmountMinor)
	assert.Equal(t, int64(913+450+733), d.Net)
	assert.Equal(t, int64(82+40+66), d.VAT, "as charged, not 20.96 x 9% = 1.89")
	assert.Equal(t, int64(913+450+733+188), d.Gross)
	assert.Equal(t, []documents.RateTotal{{RateBasisPoints: 900, Net: 2096, VAT: 188}}, d.ByRate)
	assert.Equal(t, d.Gross, d.Unpaid)
}

func TestFromInvoice_creditNoteAndDraft(t *testing.T) {
	credits := "inv-1"
	note := documents.FromInvoice(invoices.Invoice{Status: invoices.Issued, Number: "2026-0002", CreditsInvoiceID: &credits, CreditsNumber: "2026-0001", Language: "en"},
		documents.SenderFrom(profile()))
	assert.Equal(t, documents.KindCreditNote, note.Kind)
	assert.Equal(t, "2026-0001", note.CreditsNumber)
	assert.False(t, note.Payable)
	assert.Empty(t, note.PaymentReference, "a credit note is not paid")

	draft := documents.FromInvoice(invoices.Invoice{Status: invoices.Draft}, documents.SenderFrom(profile()))
	assert.True(t, draft.Draft)
	assert.Empty(t, draft.PaymentReference)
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

func TestFromOrder(t *testing.T) {
	at := time.Date(2026, 11, 27, 14, 30, 0, 0, time.UTC)
	o := oms.SalesOrder{Number: "CO-1001", OccurredAt: at, CurrencyCode: "EUR", CustomerReference: "PO-9",
		Billing:                 oms.Address{Company: "Beispiel GmbH", FirstName: "Jan", LastName: "Voorbeeld", Address1: "Marktplatz 2", Postcode: "10115", City: "Berlin", Country: "DE", Email: " jan@example.com "},
		ShippingTotalMinorUnits: 605, FeeLabel: "Pallet", FeeTotalMinorUnits: 121,
		TotalMinorUnits: 2420 + 1090 + 605 + 121, TaxTotalMinorUnits: 420 + 90 + 105 + 21}
	items := []oms.SalesOrderLineItem{
		{Name: "Coffee beans", Quantity: 2, PriceMinorUnits: 1210, TotalMinorUnits: 2420, TotalTaxMinorUnits: 420, TotalIncludesTax: true},
		{Name: "Feijão", Quantity: 1, PriceMinorUnits: 1090, TotalMinorUnits: 1090, TotalTaxMinorUnits: 90, TotalIncludesTax: true},
		{Kind: oms.LineKindShipping, Quantity: 1, TotalMinorUnits: 605, TotalTaxMinorUnits: 105, TotalIncludesTax: true},
		{Kind: oms.LineKindFee, Name: "Pallet", Quantity: 1, TotalMinorUnits: 121, TotalTaxMinorUnits: 21, TotalIncludesTax: true},
	}

	d := documents.FromOrder(o, items, []int{2100, 900, 0}, "nl", documents.SenderFrom(profile()))

	assert.Equal(t, documents.KindOrder, d.Kind)
	assert.Equal(t, "CO-1001", d.Number)
	assert.Equal(t, time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), *d.Date)
	assert.Equal(t, "PO-9", d.Reference)
	assert.Equal(t, "jan@example.com", d.RecipientEmail, "sent to the order's billing address")
	assert.Equal(t, documents.Party{Name: "Beispiel GmbH", Lines: []string{"Jan Voorbeeld", "Marktplatz 2", "10115 Berlin", "DE"}}, d.Recipient)
	assert.True(t, d.PricesIncludeTax)
	require.Len(t, d.Lines, 4)
	assert.Equal(t, documents.Line{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1210, VATRateBasisPoints: 2100, AmountMinor: 2420}, d.Lines[0])
	assert.Equal(t, 900, d.Lines[1].VATRateBasisPoints)
	assert.Equal(t, documents.Line{Shipping: true, QuantityMilli: 1000, UnitPriceMinor: 605, VATRateBasisPoints: 2100, AmountMinor: 605}, d.Lines[2])
	assert.Equal(t, "Pallet", d.Lines[3].Description)
	assert.Equal(t, int64(4236), d.Gross, "the order's own total")
	assert.Equal(t, int64(636), d.VAT)
	assert.Equal(t, int64(3600), d.Net)
	assert.Equal(t, []documents.RateTotal{{RateBasisPoints: 2100, Net: 2600, VAT: 546}, {RateBasisPoints: 900, Net: 1000, VAT: 90}}, d.ByRate)
	assert.False(t, d.Payable)
}

// A shipping line stored without VAT shows with it on a confirmation
// whose prices include VAT; a discount fee keeps its rate; an order
// discount is carried for printing under the lines.
func TestFromOrder_chargesInTheDocumentsMode(t *testing.T) {
	o := oms.SalesOrder{Number: "CO-3", DiscountTotalMinorUnits: 250, TotalMinorUnits: 1090 + 545 - 242, TaxTotalMinorUnits: 90 + 45 - 42}
	items := []oms.SalesOrderLineItem{
		{Name: "Feijão", Quantity: 1, PriceMinorUnits: 1090, TotalMinorUnits: 1090, TotalTaxMinorUnits: 90, TotalIncludesTax: true},
		{Kind: oms.LineKindShipping, Name: "PostNL", Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45},
		{Kind: oms.LineKindFee, Name: "Loyalty", Quantity: 1, TotalMinorUnits: -200, TotalTaxMinorUnits: -42},
	}

	d := documents.FromOrder(o, items, []int{2100, 900, 0}, "en", documents.SenderFrom(profile()))

	require.Len(t, d.Lines, 3)
	assert.Equal(t, documents.Line{Description: "PostNL", QuantityMilli: 1000, UnitPriceMinor: 545, VATRateBasisPoints: 900, AmountMinor: 545}, d.Lines[1])
	assert.Equal(t, documents.Line{Description: "Loyalty", QuantityMilli: 1000, UnitPriceMinor: -242, VATRateBasisPoints: 2100, AmountMinor: -242}, d.Lines[2])
	assert.Equal(t, []documents.RateTotal{{RateBasisPoints: 900, Net: 1500, VAT: 135}, {RateBasisPoints: 2100, Net: -200, VAT: -42}}, d.ByRate)
	assert.Equal(t, int64(250), d.Discount)
}

func TestFromOrder_withoutCompany(t *testing.T) {
	o := oms.SalesOrder{Number: "CO-2", Billing: oms.Address{FirstName: "Jan", LastName: "Voorbeeld", City: "Utrecht"}}

	d := documents.FromOrder(o, nil, nil, "en", documents.SenderFrom(profile()))

	assert.Equal(t, documents.Party{Name: "Jan Voorbeeld", Lines: []string{"Utrecht"}}, d.Recipient)
}

func TestFrom_keepTheLayoutPicked(t *testing.T) {
	picked := "layout-2"

	assert.Equal(t, &picked, documents.FromInvoice(invoices.Invoice{LayoutID: &picked}, documents.Sender{}).LayoutID)
	assert.Equal(t, &picked, documents.FromQuote(quotes.Quote{LayoutID: &picked}, nil, documents.Party{}, "en", documents.Sender{}).LayoutID)
	assert.Equal(t, &picked, documents.FromOrder(oms.SalesOrder{LayoutID: &picked}, nil, nil, "en", documents.Sender{}).LayoutID)
	assert.Nil(t, documents.FromInvoice(invoices.Invoice{}, documents.Sender{}).LayoutID, "none picked: the type's default")
}
