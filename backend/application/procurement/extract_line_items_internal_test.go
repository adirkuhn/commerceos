package procurement

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ocr"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
)

type textLayer string

func (t textLayer) ExtractText([]byte) (string, error) { return string(t), nil }

type countingAI struct {
	calls int
	out   []procurementDomain.ExtractedLineItem
}

func (a *countingAI) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) { return a, nil }
func (a *countingAI) ExtractLineItems(context.Context, procurementDomain.DocumentInput) (procurementDomain.DocumentExtractionResult, error) {
	a.calls++
	return procurementDomain.DocumentExtractionResult{LineItems: a.out}, nil
}

type noParser struct{}

func (noParser) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) { return nil, nil }

type scanOCR struct {
	ocr.Service
	text string
}

func (s scanOCR) Read(context.Context, ocr.File) (ocr.Text, error) { return ocr.Text{Text: s.text, Method: "ocr"}, nil }

const supplierInvoice = `Beispiel GmbH
Rechnungsnummer: R-2026-17
Rechnungsdatum: 12.05.2026

Beschreibung              Menge    Preis     Betrag
Carne Seca 1kg                10    12,00     120,00
Farofa 500g                    5     3,00      15,00

Zwischensumme                                 135,00
MwSt 19%                                       25,65
Gesamtbetrag                                  160,65
`

func TestExtract_TheRulesReadAClearInvoiceWithoutAI(t *testing.T) {
	ai := &countingAI{}

	got, err := extractLineItemsFromDocument(context.Background(), documentReaders{pdf: textLayer(supplierInvoice), ai: ai}, "application/pdf", "r.pdf", []byte("%PDF"))

	require.NoError(t, err)
	assert.Zero(t, ai.calls)
	require.Len(t, got.LineItems, 2)
	assert.Equal(t, int64(10), got.LineItems[0].Quantity)
	assert.Equal(t, int64(1200), got.LineItems[0].UnitCostMinorUnits)
	assert.Equal(t, "Beispiel GmbH", got.SuggestedSupplierName)
}

func TestExtract_AScanIsReadByOCR(t *testing.T) {
	got, err := extractLineItemsFromDocument(context.Background(), documentReaders{pdf: textLayer(""), ocr: scanOCR{text: supplierInvoice}, ai: noParser{}}, "application/pdf", "scan.pdf", []byte("%PDF"))

	require.NoError(t, err)
	assert.Len(t, got.LineItems, 2)
}

func TestExtract_AScanWithoutOCRStillNeedsText(t *testing.T) {
	_, err := extractLineItemsFromDocument(context.Background(), documentReaders{pdf: textLayer(""), ai: noParser{}}, "application/pdf", "scan.pdf", []byte("%PDF"))
	assert.ErrorIs(t, err, procurementDomain.ErrPDFHasNoExtractableText)
}

func TestExtract_UnclearTextGoesToTheAI(t *testing.T) {
	ai := &countingAI{out: []procurementDomain.ExtractedLineItem{{RawSKU: "CS-1", Quantity: 1, UnitCostMinorUnits: 100}}}

	got, err := extractLineItemsFromDocument(context.Background(), documentReaders{pdf: textLayer("some letter without amounts"), ai: ai}, "application/pdf", "x.pdf", []byte("%PDF"))

	require.NoError(t, err)
	assert.Equal(t, 1, ai.calls)
	assert.Equal(t, "CS-1", got.LineItems[0].RawSKU)

	_, err = extractLineItemsFromDocument(context.Background(), documentReaders{pdf: textLayer("some letter without amounts"), ai: noParser{}}, "application/pdf", "x.pdf", []byte("%PDF"))
	assert.ErrorIs(t, err, procurementDomain.ErrAIParsingNotConfigured)
}
