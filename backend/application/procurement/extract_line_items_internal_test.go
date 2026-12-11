package procurement

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/docread"
	"github.com/adirkuhn/commerceos/domain/ocr"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/domain/recognize"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

type textLayer string

func (t textLayer) ExtractText([]byte) (string, error) { return string(t), nil }

type countingAI struct {
	calls      int
	out        []procurementDomain.ExtractedLineItem
	name       string
	err        error
	resolveErr error
	got        procurementDomain.DocumentInput
}

func (a *countingAI) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) {
	if a.resolveErr != nil {
		return nil, a.resolveErr
	}
	return a, nil
}
func (a *countingAI) ExtractLineItems(_ context.Context, doc procurementDomain.DocumentInput) (procurementDomain.DocumentExtractionResult, error) {
	a.calls++
	a.got = doc
	return procurementDomain.DocumentExtractionResult{LineItems: a.out, SupplierName: a.name}, a.err
}

type noParser struct{}

func (noParser) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) { return nil, nil }

type scanOCR struct {
	ocr.Service
	text         string
	alternatives []ocr.Reading
	embedded     []ocr.File
}

func (s scanOCR) Read(context.Context, ocr.File) (ocr.Text, error) {
	return ocr.Text{Text: s.text, Method: "ocr", Alternatives: s.alternatives, Embedded: s.embedded}, nil
}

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

	got, err := extractLineItemsFromDocument(context.Background(), docread.NewReader(docread.Deps{TextLayer: textLayer(supplierInvoice), AI: ai}), shopParties{}, pdfFile)

	require.NoError(t, err)
	assert.Zero(t, ai.calls)
	require.Len(t, got.LineItems, 2)
	assert.Equal(t, int64(10), got.LineItems[0].Quantity)
	assert.Equal(t, int64(1200), got.LineItems[0].UnitCostMinorUnits)
	assert.Equal(t, "Beispiel GmbH", got.SuggestedSupplierName)
}

func TestExtract_AScanIsReadByOCR(t *testing.T) {
	got, err := extractLineItemsFromDocument(context.Background(), docread.NewReader(docread.Deps{TextLayer: textLayer(""), OCR: scanOCR{text: supplierInvoice}, AI: noParser{}}), shopParties{}, pdfFile)

	require.NoError(t, err)
	assert.Len(t, got.LineItems, 2)
}

func TestExtract_AScanWithoutOCRStillNeedsText(t *testing.T) {
	_, err := extractLineItemsFromDocument(context.Background(), docread.NewReader(docread.Deps{TextLayer: textLayer(""), AI: noParser{}}), shopParties{}, pdfFile)
	assert.ErrorIs(t, err, procurementDomain.ErrPDFHasNoExtractableText)
}

func TestExtract_UnclearTextGoesToTheAI(t *testing.T) {
	ai := &countingAI{out: []procurementDomain.ExtractedLineItem{{RawSKU: "CS-1", Quantity: 1, UnitCostMinorUnits: 100}}}

	got, err := extractLineItemsFromDocument(context.Background(), docread.NewReader(docread.Deps{TextLayer: textLayer("some letter without amounts"), AI: ai}), shopParties{}, pdfFile)

	require.NoError(t, err)
	assert.Equal(t, 1, ai.calls)
	assert.Equal(t, "CS-1", got.LineItems[0].RawSKU)

	_, err = extractLineItemsFromDocument(context.Background(), docread.NewReader(docread.Deps{TextLayer: textLayer("some letter without amounts"), AI: noParser{}}), shopParties{}, pdfFile)
	assert.ErrorIs(t, err, procurementDomain.ErrAIParsingNotConfigured)
}

var pdfFile = docread.File{Ref: "doc-1", Name: "scan.pdf", ContentType: "application/pdf", Data: []byte("%PDF")}

func aiLine() []procurementDomain.ExtractedLineItem {
	return []procurementDomain.ExtractedLineItem{{RawSKU: "CS-1", Quantity: 1, UnitCostMinorUnits: 100}}
}

// A scan is read several times by OCR; the AI gets the reading the rules made
// most of, as for incoming documents.
func TestExtract_TheAIGetsTheBestReading(t *testing.T) {
	const garbled, clear = "Bed lik Fat\n~~ 6x9 ^^\n", "DICKO\nTotaal 30,25\n12-05-2026\n"
	ai := &countingAI{out: aiLine(), name: "Example Drinks"}
	docs := docread.NewReader(docread.Deps{OCR: scanOCR{text: garbled, alternatives: []ocr.Reading{{Text: clear}}}, AI: ai})

	got, err := extractLineItemsFromDocument(context.Background(), docs, shopParties{}, pdfFile)

	require.NoError(t, err)
	assert.Equal(t, clear, ai.got.ExtractedText)
	assert.Equal(t, "Example Drinks", got.SuggestedSupplierName, "a name only one reading read is not held on to")
}

func TestExtract_TheSupplierName(t *testing.T) {
	const unclear = "Voorbeeld Dranken B.V.\nBTW nummer NL001234560B01\nTotaal 30,25\n"
	own := recognize.Self{Name: "Voorbeeld Dranken B.V."}
	known := []suppliersDomain.Supplier{
		{ID: "s1", Name: "Drinks to go", Status: suppliersDomain.SupplierStatusActive, Details: suppliersDomain.Details{VATNumber: "NL001234560B01"}},
		{ID: "s2", Name: "Acme", Status: suppliersDomain.SupplierStatusActive},
	}
	for name, tc := range map[string]struct {
		text    string
		ai      string
		parties shopParties
		want    string
	}{
		"the rules' name is kept when the AI read none":       {unclear, "", shopParties{}, "Voorbeeld Dranken B.V."},
		"the rules' name is kept when the AI reads another":   {unclear, "Something Else", shopParties{}, "Voorbeeld Dranken B.V."},
		"a supplier known by its VAT number gives its name":   {unclear, "Something Else", shopParties{suppliers: known}, "Drinks to go"},
		"the AI's name wins when only that is a known one":    {"Voorbeeld Dranken B.V.\nTotaal 30,25\n", "ACME", shopParties{suppliers: known}, "Acme"},
		"the shop's own company is never the supplier's name": {"Voorbeeld Dranken B.V.\nTotaal 30,25\n", "", shopParties{self: own}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			docs := docread.NewReader(docread.Deps{TextLayer: textLayer(tc.text), AI: &countingAI{out: aiLine(), name: tc.ai}})
			got, err := extractLineItemsFromDocument(context.Background(), docs, tc.parties, pdfFile)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.SuggestedSupplierName)
		})
	}
}

// Lines the rules are not sure of are kept when the AI cannot help, whatever
// the reason.
func TestExtract_UnsureLinesAreKeptWhenTheAIFails(t *testing.T) {
	const noDate = "Beispiel GmbH\nBeschreibung              Menge    Preis     Betrag\nCarne Seca 1kg                10    12,00     120,00\n\nGesamtbetrag                                  120,00\n"
	for name, ai := range map[string]procurementDomain.AIParserResolver{
		"no connection":               noParser{},
		"a connection that is broken": &countingAI{resolveErr: errors.New("cannot decrypt key")},
		"a model that fails":          &countingAI{err: errors.New("busy")},
		"a model that finds nothing":  &countingAI{},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := extractLineItemsFromDocument(context.Background(), docread.NewReader(docread.Deps{TextLayer: textLayer(noDate), AI: ai}), shopParties{}, pdfFile)
			require.NoError(t, err)
			require.Len(t, got.LineItems, 1)
			assert.Equal(t, int64(10), got.LineItems[0].Quantity)
		})
	}
}

func TestExtract_ABrokenConnectionIsReportedWithoutLines(t *testing.T) {
	broken := errors.New("cannot decrypt key")
	docs := docread.NewReader(docread.Deps{TextLayer: textLayer("some letter without amounts"), AI: &countingAI{resolveErr: broken}})
	_, err := extractLineItemsFromDocument(context.Background(), docs, shopParties{}, pdfFile)
	assert.ErrorIs(t, err, broken)
}

func TestExtract_AnEmbeddedEInvoiceWins(t *testing.T) {
	xml, err := os.ReadFile("../../domain/recognize/testdata/cii_invoice.xml")
	require.NoError(t, err)
	want, err := recognize.ParseEInvoice(xml)
	require.NoError(t, err)
	docs := docread.NewReader(docread.Deps{OCR: scanOCR{text: "nothing useful", embedded: []ocr.File{{Name: "factur-x.xml", Data: xml}}}, AI: noParser{}})

	got, err := extractLineItemsFromDocument(context.Background(), docs, shopParties{}, pdfFile)

	require.NoError(t, err)
	assert.Len(t, got.LineItems, len(want.Lines))
	assert.Equal(t, want.Currency.V, got.SuggestedCurrencyCode)
	assert.Equal(t, want.Supplier.Name, got.SuggestedSupplierName)
}

// A browser may send a PDF as any file.
func TestExtract_APDFIsKnownByItsName(t *testing.T) {
	docs := docread.NewReader(docread.Deps{TextLayer: textLayer(supplierInvoice)})
	for _, f := range []docread.File{
		{Name: "Order.PDF", ContentType: "application/octet-stream"}, {Name: "order.pdf"}, {Name: "order", ContentType: "application/pdf; charset=binary"},
	} {
		got, err := extractLineItemsFromDocument(context.Background(), docs, shopParties{}, f)
		require.NoError(t, err, f.Name)
		assert.Len(t, got.LineItems, 2)
	}
}
