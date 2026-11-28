package docpdf

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
)

func TestMoney(t *testing.T) {
	assert.Equal(t, "€ 1.234,56", money(123456, "EUR", "nl"))
	assert.Equal(t, "€1,234.56", money(123456, "EUR", "en"))
	assert.Equal(t, "-€ 0,05", money(-5, "EUR", "pt-BR"))
	assert.Equal(t, "€ 1.000.000,00", money(100000000, "EUR", "nl"))
	assert.Equal(t, "CHF 12.00", money(1200, "CHF", "en"))
}

func TestQuantityAndRate(t *testing.T) {
	assert.Equal(t, "1,5", quantity(1500, "nl"))
	assert.Equal(t, "2", quantity(2000, "en"))
	assert.Equal(t, "-0.125", quantity(-125, "en"))
	assert.Equal(t, "21%", rate(2100, "nl"))
	assert.Equal(t, "5,5%", rate(550, "nl"))
}

func TestFilename(t *testing.T) {
	assert.Equal(t, "factuur-2026-0001.pdf", Filename(documents.Document{Kind: documents.KindInvoice, Language: "nl", Number: "2026-0001"}))
	assert.Equal(t, "credit-note-2026-0002.pdf", Filename(documents.Document{Kind: documents.KindCreditNote, Language: "en", Number: "2026-0002"}))
	assert.Equal(t, "orderbevestiging-CO-1001.pdf", Filename(documents.Document{Kind: documents.KindOrder, Language: "nl", Number: "CO-1001"}))
	assert.Equal(t, "confirmacao-de-pedido-CO-1.pdf", Filename(documents.Document{Kind: documents.KindOrder, Language: "pt-BR", Number: "CO-1"}))
	assert.Equal(t, "orcamento-rascunho.pdf", Filename(documents.Document{Kind: documents.KindQuote, Language: "pt-BR"}))
}
