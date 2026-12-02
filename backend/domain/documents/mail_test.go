package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
)

func mailDoc(kind documents.Kind, lang, name string) documents.Document {
	return documents.Document{Kind: kind, Language: lang, Number: "Q-0007", Currency: "EUR", Gross: 123456,
		Sender: documents.Sender{Party: documents.Party{Name: "Example Shop B.V."}}, Recipient: documents.Party{Name: name}}
}

func TestDefaultEmail_Quote(t *testing.T) {
	subject, body := documents.DefaultEmail(mailDoc(documents.KindQuote, "en", "Jan Voorbeeld"))

	assert.Equal(t, "Quote Q-0007 from Example Shop B.V.", subject)
	assert.Equal(t, "Dear Jan Voorbeeld,\n\nPlease find attached our quote Q-0007 for €1,234.56. Let us know if you have any questions.\n\nKind regards,\nExample Shop B.V.", body)
}

func TestDefaultEmail_OrderInTheDocumentsLanguage(t *testing.T) {
	subject, body := documents.DefaultEmail(mailDoc(documents.KindOrder, "nl", ""))

	assert.Equal(t, "Orderbevestiging Q-0007 van Example Shop B.V.", subject)
	assert.Contains(t, body, "Hallo,\n\nBedankt voor je bestelling.")
	assert.Contains(t, body, "€ 1.234,56")
}

func TestDefaultEmail_UnknownLanguageIsEnglish(t *testing.T) {
	subject, _ := documents.DefaultEmail(mailDoc(documents.KindQuote, "xx", ""))
	assert.Equal(t, "Quote Q-0007 from Example Shop B.V.", subject)

	subject, _ = documents.DefaultEmail(mailDoc(documents.KindQuote, "pt-BR", ""))
	assert.Equal(t, "Orçamento Q-0007 de Example Shop B.V.", subject)
}
