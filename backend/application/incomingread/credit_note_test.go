package incomingread

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/recognize"
)

// A credit note read from a PDF's text is proposed as one, with its lines
// as printed: positive. The total read is too, so it compares with the
// document's.
func TestPropose_CreditNoteKeepsItsAmountsAsPrinted(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "domain", "recognize", "testdata", "pt_nota_credito.txt"))
	require.NoError(t, err)
	e := recognize.ParseText(string(data), today)

	p := propose(e, proposalInput{kind: incoming.PurchaseInvoice, codes: codes(), language: locale.Portuguese})

	require.True(t, p.Kind.Set)
	assert.Equal(t, incoming.CreditNote, p.Kind.V)
	assert.Equal(t, incoming.MarkRead, p.Kind.Mark)
	require.Len(t, p.Lines.V, 3)
	assert.Equal(t, incoming.MarkRead, p.Lines.Mark)
	assert.Equal(t, "ARROZ BRANCO EXEMPLO 6 X 5KG", p.Lines.V[2].Description)
	assert.Equal(t, int64(18000), p.Lines.V[2].QuantityMilli)
	assert.Equal(t, int64(745), p.Lines.V[2].UnitPriceMinor)
	assert.Equal(t, "none", *p.Lines.V[2].VATCodeID)
	assert.Equal(t, int64(21570), *p.readTotal)
	assert.Equal(t, int64(21570), grossOf(p.Lines.V, false))
	assert.Equal(t, "NC EX1/0012", p.Reference.V)
}

// Reading fills a draft's kind with credit note.
func TestApply_ReadCreditNoteSetsTheKind(t *testing.T) {
	d, err := incoming.New("t", incoming.PurchaseInvoice, "EUR", today)
	require.NoError(t, err)
	e := recognize.Extraction{Kind: sure(recognize.KindCreditNote), TotalInclTax: sure(recognize.Amount(1000)),
		Lines: []recognize.Line{{Description: "Return", Quantity: sure("1"), Price: sure(recognize.Amount(1000)), TaxRate: sure("0")}}}
	p := propose(e, proposalInput{kind: d.Kind, codes: codes()})

	var r incoming.Recognition
	_, err = r.Apply(d, p.Proposal, today)
	require.NoError(t, err)
	assert.Equal(t, incoming.CreditNote, d.Kind)
	assert.Equal(t, int64(1000), d.Totals().Gross)
	assert.Equal(t, int64(-1000), d.Owed())
}
