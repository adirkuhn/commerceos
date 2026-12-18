package docread_test

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/docread"
	"github.com/adirkuhn/commerceos/domain/ocr"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/domain/recognize"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

var day = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

type layer struct {
	text string
	err  error
}

func (l layer) ExtractText([]byte) (string, error) { return l.text, l.err }

type service struct {
	ocr.Service
	text ocr.Text
	err  error
}

func (s service) Read(context.Context, ocr.File) (ocr.Text, error) { return s.text, s.err }

type model struct {
	res        procurementDomain.DocumentExtractionResult
	err        error
	resolveErr error
	none       bool
}

func (m model) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) {
	if m.none || m.resolveErr != nil {
		return nil, m.resolveErr
	}
	return m, nil
}

func (m model) ExtractLineItems(context.Context, procurementDomain.DocumentInput) (procurementDomain.DocumentExtractionResult, error) {
	return m.res, m.err
}

func TestRead_WhyAFileCannotBeRead(t *testing.T) {
	broken, pdf := errors.New("broken"), "application/pdf"
	for name, tc := range map[string]struct {
		deps docread.Deps
		typ  string
		want error
	}{
		"XML that is no e-invoice":         {docread.Deps{}, "text/xml", docread.ErrNotAnEInvoice},
		"a photo without OCR":              {docread.Deps{TextLayer: layer{text: "x"}}, "image/jpeg", docread.ErrNeedsOCR},
		"a photo, OCR unavailable":         {docread.Deps{OCR: service{err: ocr.ErrUnavailable}}, "image/jpeg", docread.ErrNeedsOCR},
		"a photo, OCR failed":              {docread.Deps{OCR: service{err: broken}}, "image/jpeg", docread.ErrOCRFailed},
		"a scanned PDF without OCR":        {docread.Deps{TextLayer: layer{text: " \n"}}, pdf, docread.ErrNeedsOCR},
		"a PDF whose text layer is broken": {docread.Deps{TextLayer: layer{err: broken}}, pdf, broken},
	} {
		_, err := docread.NewReader(tc.deps).Read(context.Background(), docread.File{ContentType: tc.typ}, recognize.Self{}, day)
		assert.ErrorIs(t, err, tc.want, name)
	}
}

func TestRead_OCRFirstThenTheTextLayer(t *testing.T) {
	f := docread.File{ContentType: "application/pdf"}
	own := layer{text: "Totaal 10,00\n"}
	read := func(s service) recognize.Extraction {
		e, err := docread.NewReader(docread.Deps{TextLayer: own, OCR: s}).Read(context.Background(), f, recognize.Self{}, day)
		require.NoError(t, err)
		return e
	}

	e := read(service{text: ocr.Text{Text: "Totaal 20,00\n", Method: "ocr"}})
	assert.Equal(t, recognize.SourceOCR, e.Source)
	assert.Equal(t, "Totaal 20,00\n", e.Text)
	assert.Equal(t, recognize.SourceText, read(service{text: ocr.Text{Text: "Totaal 20,00\n", Method: "text"}}).Source)
	for _, err := range []error{ocr.ErrUnavailable, errors.New("broken")} {
		assert.Equal(t, own.text, read(service{err: err}).Text, "a PDF is read here when OCR cannot")
	}
}

func TestAskAI(t *testing.T) {
	broken := errors.New("broken")
	lines := procurementDomain.DocumentExtractionResult{SupplierName: "Secret Name", LineItems: []procurementDomain.ExtractedLineItem{{RawDescription: "Secret Item"}}}
	for name, tc := range map[string]struct {
		ai   procurementDomain.AIParserResolver
		want error
		log  string
	}{
		"none possible":       {nil, docread.ErrNoAI, ""},
		"none set up":         {model{none: true}, docread.ErrNoAI, "file doc-1: no AI connection"},
		"a broken connection": {model{resolveErr: broken}, broken, "file doc-1: connection: broken"},
		"a failing model":     {model{err: broken}, broken, "file doc-1: broken"},
		"an answer":           {model{res: lines}, nil, "file doc-1: read 1 lines, supplier name true"},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			log.SetOutput(&out)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })
			res, err := docread.NewReader(docread.Deps{AI: tc.ai}).AskAI(context.Background(), docread.File{Ref: "doc-1", Name: "secret.pdf"}, "text", false)
			if tc.want == nil {
				require.NoError(t, err)
				assert.Equal(t, lines, res)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
			assert.Contains(t, out.String(), tc.log)
			assert.NotContains(t, out.String(), "ecret", "nothing of the document is logged")
		})
	}
}

func TestMatchSupplier(t *testing.T) {
	all := []suppliersDomain.Supplier{
		{ID: "old", Name: "Old", Details: suppliersDomain.Details{VATNumber: "NL001234560B01"}},
		{ID: "s1", Name: "Drinks", Email: "info@drinks.example", Status: suppliersDomain.SupplierStatusActive,
			Details: suppliersDomain.Details{VATNumber: "NL001234560B01", IBAN: "NL91ABNA0417164300"}},
	}
	s, by := docread.MatchSupplier(recognize.Supplier{VATNumber: "NL001234560B01"}, all, recognize.Self{})
	require.NotNil(t, s)
	assert.Equal(t, "s1", s.ID, "an inactive supplier is left out")
	assert.Equal(t, recognize.ByVATNumber, by)
	s, _ = docread.MatchSupplier(recognize.Supplier{Name: "Nobody"}, all, recognize.Self{})
	assert.Nil(t, s)
}

func TestTakeName(t *testing.T) {
	for name, tc := range map[string]struct {
		e            recognize.Extraction
		ai           string
		unidentified bool
		want         string
	}{
		"none read":     {recognize.Extraction{}, " Drinks ", false, "Drinks"},
		"unbacked":      {recognize.Extraction{Supplier: recognize.Supplier{Name: "DICKO"}, NameUnbacked: true}, "Drinks", false, "Drinks"},
		"unidentified":  {recognize.Extraction{Supplier: recognize.Supplier{Name: "DICKO"}}, "Drinks", true, "Drinks"},
		"backed":        {recognize.Extraction{Supplier: recognize.Supplier{Name: "Shop B.V."}}, "Drinks", false, "Shop B.V."},
		"the AI's none": {recognize.Extraction{Supplier: recognize.Supplier{Name: "DICKO"}, NameUnbacked: true}, " ", true, "DICKO"},
	} {
		before := tc.e.Supplier.Name
		assert.Equal(t, tc.want != before, docread.TakeName(&tc.e, tc.ai, tc.unidentified), name)
		assert.Equal(t, tc.want, tc.e.Supplier.Name, name)
	}
}

func TestUnidentified(t *testing.T) {
	all := []suppliersDomain.Supplier{{ID: "s1", Name: "Example Drinks", Status: suppliersDomain.SupplierStatusActive}}
	for name, tc := range map[string]struct {
		read recognize.Supplier
		want bool
	}{
		"nothing read":           {recognize.Supplier{}, true},
		"a name nothing backs":   {recognize.Supplier{Name: "DICKO"}, true},
		"a supplier of the shop": {recognize.Supplier{Name: "Example Drinks"}, false},
		"a VAT number":           {recognize.Supplier{Name: "DICKO", VATNumber: "NL001234560B01"}, false},
		"a KVK number":           {recognize.Supplier{Name: "DICKO", KVK: "12345678"}, false},
		"an IBAN":                {recognize.Supplier{Name: "DICKO", IBAN: "NL02ABNA0123456789"}, false},
		"a legal form":           {recognize.Supplier{Name: "Dicko B.V."}, false},
		"its own website":        {recognize.Supplier{Name: "Dicko", Website: "www.dicko.nl"}, false},
	} {
		assert.Equal(t, tc.want, docread.Unidentified(tc.read, all, recognize.Self{}), name)
	}
}

func TestSelf(t *testing.T) {
	assert.Equal(t, recognize.Self{}, docread.Self(nil))
	got := docread.Self(&settingsDomain.CompanyProfile{TradingName: "Own Shop", VATNumber: "NL123456782B01", IBAN: "NL20INGB0001234567"})
	assert.Equal(t, "Own Shop", got.Name)
	assert.Equal(t, []string{"NL20INGB0001234567"}, got.IBANs)
}
