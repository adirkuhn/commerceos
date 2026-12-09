package documents

import "github.com/adirkuhn/commerceos/domain/workflows"

// QuoteValues are the values a quote's email names (workflows.QuotePlaceholders);
// link is where it is answered online, "" leaving {link} as typed.
func QuoteValues(d Document, link string) map[workflows.Placeholder]string {
	v := map[workflows.Placeholder]string{
		workflows.PQuoteNumber: d.Number,
		workflows.PQuoteDate:   Date(d.Date),
		workflows.PAmount:      Money(d.Gross, d.Currency, d.Language),
		workflows.PCompany:     d.Sender.Name,
		workflows.PCustomer:    d.Recipient.Name,
	}
	if d.ValidUntil != nil {
		v[workflows.PValidUntil] = Date(d.ValidUntil)
	}
	if link != "" {
		v[workflows.PLink] = link
	}
	return v
}

// FillQuoteText is a quote's email subject or text with its values filled in.
func FillQuoteText(d Document, text, link string) string {
	return workflows.Fill(text, QuoteValues(d, link))
}

// quoteLinkLabels name the button under a quote's email that opens it
// online, per language.
var quoteLinkLabels = map[string]string{
	"en":    "View and answer the quote",
	"nl":    "Offerte bekijken en beantwoorden",
	"pt-BR": "Ver e responder ao orçamento",
}

// QuoteLinkLabel is the button's words in the document's language.
func QuoteLinkLabel(lang string) string { return quoteLinkLabels[language(lang)] }
