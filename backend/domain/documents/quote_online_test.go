package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
)

func TestFillQuoteText(t *testing.T) {
	date := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	until := date.AddDate(0, 0, 30)
	d := documents.Document{Kind: documents.KindQuote, Language: "nl", Number: "Q-0007", Date: &date, ValidUntil: &until,
		Gross: 12100, Currency: "EUR", Sender: documents.Sender{Party: documents.Party{Name: "Example Shop"}}, Recipient: documents.Party{Name: "Beispiel GmbH"}}

	got := documents.FillQuoteText(d, "{quote_number} van {quote_date} tot {valid_until}: {amount} voor {customer} van {company} -> {link}", "https://example.com/q/abc")
	assert.Equal(t, "Q-0007 van 03-12-2026 tot 02-01-2027: € 121,00 voor Beispiel GmbH van Example Shop -> https://example.com/q/abc", got)
	assert.Contains(t, documents.FillQuoteText(d, "see {link}", ""), "{link}", "no link yet")
	assert.Equal(t, "Offerte bekijken en beantwoorden", documents.QuoteLinkLabel("nl"))
	assert.Equal(t, "View and answer the quote", documents.QuoteLinkLabel("fr"))
}
