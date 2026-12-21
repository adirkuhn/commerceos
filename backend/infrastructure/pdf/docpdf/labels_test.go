package docpdf

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
)

func TestQuantityAndRate(t *testing.T) {
	assert.Equal(t, "1,5", quantity(1500, "nl"))
	assert.Equal(t, "2", quantity(2000, "en"))
	assert.Equal(t, "-0.125", quantity(-125, "en"))
	assert.Equal(t, "21%", rate(2100, "nl"))
	assert.Equal(t, "5,5%", rate(550, "nl"))
}

func doc(kind documents.Kind, lang, to, number string) documents.Document {
	return documents.Document{Kind: kind, Language: lang, Number: number, Draft: number == "", Recipient: documents.Party{Name: to}}
}

func TestFilename(t *testing.T) {
	cases := []struct {
		name string
		d    documents.Document
		want string
	}{
		{"company", doc(documents.KindInvoice, "nl", "Acme BV", "2026-3153"), "Acme BV - 2026-3153.pdf"},
		{"person", doc(documents.KindInvoice, "en", "Maria Silva", "2026-3154"), "Maria Silva - 2026-3154.pdf"},
		{"no name", doc(documents.KindInvoice, "en", "", "2026-3155"), "2026-3155.pdf"},
		{"credit note", doc(documents.KindCreditNote, "en", "Acme BV", "2026-0002"), "Acme BV - 2026-0002.pdf"},
		{"quote", doc(documents.KindQuote, "nl", "Acme BV", "Q-0007"), "Acme BV - Q-0007.pdf"},
		{"order", doc(documents.KindOrder, "nl", "Acme BV", "CO-1001"), "Acme BV - CO-1001.pdf"},
		{"draft", doc(documents.KindQuote, "pt-BR", "Acme BV", ""), "Acme BV - rascunho.pdf"},
		{"draft without name", doc(documents.KindQuote, "pt-BR", "", ""), "Orçamento - rascunho.pdf"},
		{"draft credit note without name", doc(documents.KindCreditNote, "nl", " ", ""), "Creditfactuur - concept.pdf"},
		{"unsafe characters", doc(documents.KindInvoice, "en", `Café: "Zé" <A/B>\C|D?*`, "2026-1"), "Café Zé ABCD - 2026-1.pdf"},
		{"slashes in the number", doc(documents.KindInvoice, "en", "Acme BV", "2026/12:1"), "Acme BV - 2026-12-1.pdf"},
		{"control characters and spaces", doc(documents.KindInvoice, "en", "  Acme\tBV\n\x00 ", "1"), "Acme BV - 1.pdf"},
		{"emoji kept", doc(documents.KindInvoice, "en", "Bakery 🍞", "7"), "Bakery 🍞 - 7.pdf"},
		{"dots trimmed", doc(documents.KindInvoice, "en", "..Acme Inc.", "8"), "Acme Inc - 8.pdf"},
		{"only unsafe", doc(documents.KindInvoice, "en", `/:*?`, "9"), "9.pdf"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, Filename(c.d))
		})
	}
}

func TestFilename_capsLengthKeepingTheNumber(t *testing.T) {
	long := strings.Repeat("Ação ", 60)
	got := Filename(doc(documents.KindInvoice, "pt-BR", long, "2026-0001"))
	stem := strings.TrimSuffix(got, ".pdf")
	assert.LessOrEqual(t, utf8.RuneCountInString(stem), 100)
	assert.True(t, strings.HasSuffix(stem, " - 2026-0001"), got)
	assert.True(t, strings.HasPrefix(stem, "Ação Ação"), got)
	assert.True(t, utf8.ValidString(got))
	assert.NotContains(t, stem, "  ")
	assert.False(t, strings.HasSuffix(strings.TrimSuffix(stem, " - 2026-0001"), " "), got)
}

func TestFilenameAs_otherExtension(t *testing.T) {
	assert.Equal(t, "Acme BV - 2026-3153.xml", FilenameAs(doc(documents.KindInvoice, "nl", "Acme BV", "2026-3153"), ".xml"))
}
