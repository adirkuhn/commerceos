package documents

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
)

// sampleWords are the preview's made-up lines, in the shop's language.
var sampleWords = map[string][3]string{
	"en":    {"Sample product", "Delivery", "Thank you for your order."},
	"nl":    {"Voorbeeldproduct", "Bezorging", "Bedankt voor je bestelling."},
	"pt-BR": {"Produto de exemplo", "Entrega", "Obrigado pelo seu pedido."},
}

// sample is a made-up document of kind k from the shop, to preview a
// layout with.
func sample(k layouts.Kind, sender documents.Sender, lang, currency string) documents.Document {
	words, ok := sampleWords[lang]
	if !ok {
		lang, words = "en", sampleWords["en"]
	}
	if currency == "" {
		currency = "EUR"
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	due := today.AddDate(0, 0, 14)
	d := documents.Document{
		Kind: documents.KindInvoice, Language: lang, Number: today.Format("2006") + "-0001", Date: &today, DueDate: &due, Payable: true,
		Sender: sender, Recipient: documents.Party{Name: "Jan Voorbeeld", Lines: []string{"Voorbeeldstraat 1", "1234 AB Utrecht"}},
		Currency: currency, Notes: words[2],
		Lines: []documents.Line{
			{Description: words[0], QuantityMilli: 2000, UnitPriceMinor: 1250, VATRateBasisPoints: 2100, AmountMinor: 2500},
			{Description: words[1], QuantityMilli: 1000, UnitPriceMinor: 495, VATRateBasisPoints: 2100, AmountMinor: 495},
		},
	}
	d.Net, d.VAT = 2995, 629
	d.Gross = d.Net + d.VAT
	d.ByRate = []documents.RateTotal{{RateBasisPoints: 2100, Net: d.Net, VAT: d.VAT}}
	d.Unpaid = d.Gross
	d.PaymentReference, _ = invoices.RFReference(d.Number)
	switch k {
	case layouts.KindQuote:
		d.Kind, d.ValidUntil, d.DueDate, d.Payable = documents.KindQuote, &due, nil, false
	case layouts.KindOrder:
		d.Kind, d.DueDate, d.Payable = documents.KindOrder, nil, false
	}
	return d
}
