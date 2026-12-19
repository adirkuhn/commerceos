package incomingread

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/ocr"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 4; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// fakes ------------------------------------------------------------------

type fakeDocs struct {
	incoming.Repository
	docs map[string]incoming.Document
}

func (f *fakeDocs) Get(_ context.Context, id string) (*incoming.Document, error) {
	d, ok := f.docs[id]
	if !ok {
		return nil, incoming.ErrNotFound
	}
	d.Lines = append([]incoming.Line(nil), d.Lines...)
	return &d, nil
}

func (f *fakeDocs) Update(_ context.Context, d *incoming.Document) error {
	old := f.docs[d.ID]
	c := *d
	c.Attachments = old.Attachments
	f.docs[d.ID] = c
	return nil
}

type fakeRecs struct {
	recs map[string]incoming.Recognition
}

func (f *fakeRecs) GetRecognition(_ context.Context, id string) (*incoming.Recognition, error) {
	r, ok := f.recs[id]
	if !ok {
		return nil, nil
	}
	return &r, nil
}

func (f *fakeRecs) SaveRecognition(_ context.Context, r *incoming.Recognition) error {
	f.recs[r.DocumentID] = *r
	return nil
}

func (f *fakeRecs) LockRecognition(_ context.Context, d incoming.Document, now time.Time) (*incoming.Recognition, error) {
	r, ok := f.recs[d.ID]
	if !ok {
		r = *incoming.NewRecognition(d, now)
		f.recs[d.ID] = r
	}
	return &r, nil
}

type fakeMemory struct{ mem incoming.SupplierMemory }

func (f fakeMemory) Remember(context.Context, []incoming.MemoryEntry) error { return nil }
func (f fakeMemory) Memory(context.Context, string, incoming.Kind) (incoming.SupplierMemory, error) {
	return f.mem, nil
}

type fakeSuppliers struct {
	suppliersDomain.SupplierRepository
	all []suppliersDomain.Supplier
}

func (f fakeSuppliers) List(context.Context) ([]suppliersDomain.Supplier, error) { return f.all, nil }

type fakeVAT struct{ vat.Repository }

func (fakeVAT) List(context.Context) ([]vat.Code, error) { return codes(), nil }

type fakeCompany struct {
	settingsDomain.CompanyProfileRepository
}

func (fakeCompany) Get(context.Context) (*settingsDomain.CompanyProfile, error) {
	return &settingsDomain.CompanyProfile{LegalName: "Example Shop B.V.", VATNumber: "NL123456782B01", IBAN: "NL20INGB0001234567"}, nil
}

type fakeShop struct{ settingsDomain.Repository }

func (fakeShop) Get(context.Context) (*settingsDomain.TenantSettings, error) {
	return &settingsDomain.TenantSettings{Language: locale.Dutch}, nil
}

type fakeFiles map[string][]byte

func (f fakeFiles) Get(_ context.Context, url string) (io.ReadCloser, error) {
	b, ok := f[url]
	if !ok {
		return nil, errors.New("gone")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

type fakeText struct {
	text string
	err  error
}

func (f fakeText) ExtractText([]byte) (string, error) { return f.text, f.err }

type fakeOCR struct {
	ocr.Service
	text  ocr.Text
	err   error
	calls int
}

func (f *fakeOCR) Read(context.Context, ocr.File) (ocr.Text, error) {
	f.calls++
	return f.text, f.err
}

type fakeAI struct {
	res        procurementDomain.DocumentExtractionResult
	resolveErr error
	calls      int
	got        procurementDomain.DocumentInput
}

func (f *fakeAI) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) {
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	return f, nil
}
func (f *fakeAI) ExtractLineItems(_ context.Context, doc procurementDomain.DocumentInput) (procurementDomain.DocumentExtractionResult, error) {
	f.calls++
	f.got = doc
	return f.res, nil
}

type noAI struct{}

func (noAI) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) { return nil, nil }

// setup ------------------------------------------------------------------

const invoiceText = `Beispiel GmbH
Example Street 1
1234 AB Amsterdam
IBAN NL91ABNA0417164300

Factuur
Factuurnummer: F-2026-17
Factuurdatum: 12-05-2026

Omschrijving              Aantal    Prijs     Totaal
Printer paper                  2    50,00     100,00

Subtotaal                                     100,00
BTW 21%                                        21,00
Totaal                                        121,00
`

type world struct {
	docs  *fakeDocs
	recs  *fakeRecs
	out   *eventrecordtest.Outbox
	deps  Deps
	files fakeFiles
}

func newWorld(t *testing.T, att incoming.Attachment, data []byte) *world {
	day := time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC)
	d := incoming.Document{ID: "doc-1", TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR",
		Attachments: []incoming.Attachment{att}}
	w := &world{
		docs: &fakeDocs{docs: map[string]incoming.Document{"doc-1": d}}, recs: &fakeRecs{recs: map[string]incoming.Recognition{}},
		out: &eventrecordtest.Outbox{}, files: fakeFiles{att.URL: data},
	}
	w.deps = Deps{
		DB: mockDB(t), Documents: w.docs, Recognitions: w.recs, Memory: fakeMemory{},
		Suppliers: fakeSuppliers{all: []suppliersDomain.Supplier{{ID: "sup-1", Name: "Beispiel GmbH", Status: suppliersDomain.SupplierStatusActive,
			Details: suppliersDomain.Details{IBAN: "NL91ABNA0417164300"}}}},
		VATCodes: fakeVAT{}, Company: fakeCompany{}, Shop: fakeShop{}, Files: w.files, TextLayer: fakeText{text: invoiceText},
		AI: noAI{}, Outbox: w.out, Now: func() time.Time { return day },
	}
	return w
}

func pdf() incoming.Attachment {
	return incoming.Attachment{ID: "att-1", FileName: "scan.pdf", ContentType: "application/pdf", URL: "mem://scan"}
}

// tests ------------------------------------------------------------------

func TestRead_FillsTheDraftFromThePDFTextLayer(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	d := w.docs.docs["doc-1"]
	require.NotNil(t, d.SupplierID)
	assert.Equal(t, "sup-1", *d.SupplierID, "matched by IBAN")
	assert.Equal(t, "F-2026-17", d.Reference)
	require.NotNil(t, d.DocumentDate)
	assert.Equal(t, time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC), *d.DocumentDate)
	require.Len(t, d.Lines, 1)
	assert.Equal(t, "high", *d.Lines[0].VATCodeID)
	assert.Equal(t, int64(12100), d.Totals().Gross)

	rec := w.recs.recs["doc-1"]
	assert.Equal(t, incoming.ReadDone, rec.Status)
	assert.Equal(t, "text", rec.Source)
	assert.Equal(t, incoming.MarkRead, rec.Marks[incoming.FieldSupplier])
	assert.Equal(t, "Beispiel GmbH", rec.Supplier.Name)

	e, err := w.out.Only()
	require.NoError(t, err)
	assert.Equal(t, "incoming.document.read", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), "Beispiel")
	assert.NotContains(t, fmt.Sprint(e.Payload), "scan.pdf")
}

func TestRead_KeepsWhatTheUserChangedMeanwhile(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	d := w.docs.docs["doc-1"]
	d.Reference = "MINE"
	w.docs.docs["doc-1"] = d
	rec := incoming.NewRecognition(d, time.Now())
	rec.Touch(incoming.FieldReference)
	w.recs.recs["doc-1"] = *rec

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, "MINE", w.docs.docs["doc-1"].Reference)
	assert.Equal(t, "sup-1", *w.docs.docs["doc-1"].SupplierID)
}

func TestRead_OnlyAPendingReading(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.recs.recs["doc-1"] = incoming.Recognition{DocumentID: "doc-1", Status: incoming.ReadDone}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Empty(t, w.docs.docs["doc-1"].Reference)
	assert.Empty(t, w.out.Subjects())
}

func TestRead_AScanWithoutOCRCannotBeRead(t *testing.T) {
	w := newWorld(t, incoming.Attachment{ID: "a", ContentType: "image/jpeg", URL: "mem://photo"}, []byte{0xff, 0xd8})

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	rec := w.recs.recs["doc-1"]
	assert.Equal(t, incoming.ReadUnreadable, rec.Status)
	assert.Equal(t, CodeNeedsOCR, rec.ErrorCode)
}

func TestRead_AScanThroughOCRWithItsAlternatives(t *testing.T) {
	w := newWorld(t, incoming.Attachment{ID: "a", ContentType: "image/jpeg", URL: "mem://photo"}, []byte{0xff, 0xd8})
	o := &fakeOCR{text: ocr.Text{Text: "~~ garbled ~~", Method: "ocr", Alternatives: []ocr.Reading{{Method: "rapidocr", Text: invoiceText}}}}
	w.deps.OCR = o

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, 1, o.calls)
	assert.Equal(t, "F-2026-17", w.docs.docs["doc-1"].Reference)
	assert.Equal(t, "ocr", w.recs.recs["doc-1"].Source)
}

// photoReceipt is a draft receipt with a phone photo of a till receipt whose
// name is in its logo only, as the OCR service's engines read it (GitHub
// issue 16), from a supplier of the shop.
func photoReceipt(t *testing.T) *world {
	t.Helper()
	w := newWorld(t, incoming.Attachment{ID: "a1", URL: "u", ContentType: "image/jpeg"}, []byte("jpg"))
	d := w.docs.docs["doc-1"]
	d.Kind = incoming.Receipt
	w.docs.docs["doc-1"] = d
	w.deps.Suppliers = fakeSuppliers{all: []suppliersDomain.Supplier{{ID: "drinks", Name: "Example Drinks", Status: suppliersDomain.SupplierStatusActive,
		Details: suppliersDomain.Details{VATNumber: "NL001234560B01"}}}}
	var texts []string
	for _, mode := range []string{"psm3", "psm4", "rapidocr", "psm6"} {
		b, err := readFixture("../../domain/recognize/testdata/nl_photo_receipt_" + mode + ".txt")
		require.NoError(t, err)
		texts = append(texts, string(b))
	}
	w.deps.OCR = &fakeOCR{text: ocr.Text{Text: texts[0], Method: "ocr", Alternatives: []ocr.Reading{{Text: texts[1]}, {Text: texts[2]}, {Text: texts[3]}}}}
	w.deps.Now = func() time.Time { return time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) }
	return w
}

func TestRead_APhotoOfAReceiptFromAKnownSupplier(t *testing.T) {
	w := photoReceipt(t)

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	got, rec := w.docs.docs["doc-1"], w.recs.recs["doc-1"]
	require.NotNil(t, got.SupplierID)
	assert.Equal(t, "drinks", *got.SupplierID)
	assert.Equal(t, "Example Drinks", rec.Supplier.Name)
	assert.True(t, got.PricesIncludeTax)
	require.Len(t, got.Lines, 3)
	assert.Equal(t, []int{900, 900, 0}, []int{got.Lines[0].VATRateBasisPoints, got.Lines[1].VATRateBasisPoints, got.Lines[2].VATRateBasisPoints})
	assert.Equal(t, int64(6000), got.Lines[2].QuantityMilli)
	assert.Equal(t, int64(6294), got.Totals().Gross)
	assert.Equal(t, int64(445), got.Totals().VAT)
	assert.Equal(t, int64(6294), *rec.ReadTotalMinor)
}

// A save that left the receipt without lines made them the user's: reading it
// again must still fill them in.
func TestRead_AgainFillsTheLinesLeftEmpty(t *testing.T) {
	w := photoReceipt(t)
	w.recs.recs["doc-1"] = incoming.Recognition{DocumentID: "doc-1", Status: incoming.ReadPending, Marks: map[incoming.Field]incoming.Mark{},
		Touched: []incoming.Field{incoming.FieldLines, incoming.FieldCategories, incoming.FieldReference}}
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	got := w.docs.docs["doc-1"]
	require.Len(t, got.Lines, 3)
	assert.Equal(t, int64(6294), got.Totals().Gross)
	assert.Equal(t, int64(445), got.Totals().VAT)
	assert.Equal(t, 900, got.Lines[0].VATRateBasisPoints)
	assert.Regexp(t, `incomingread: document doc-1: filled \[.*lines.*\], the user's \[reference\]`, out.String())
	assert.NotContains(t, out.String(), "MINERAL", "no content of the document")
}

func TestRead_OCRUnavailableFallsBackToTheTextLayer(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.OCR = &fakeOCR{err: ocr.ErrUnavailable}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, "F-2026-17", w.docs.docs["doc-1"].Reference)
}

func TestRead_AnEmbeddedEInvoiceWins(t *testing.T) {
	ubl, err := readFixture("../../domain/recognize/testdata/cii_invoice.xml")
	require.NoError(t, err)
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.OCR = &fakeOCR{text: ocr.Text{Text: "nothing useful", Method: "text", Embedded: []ocr.File{{Name: "factur-x.xml", Data: ubl}}}}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, "e_invoice", w.recs.recs["doc-1"].Source)
	assert.NotEmpty(t, w.docs.docs["doc-1"].Lines)
}

func TestRead_AIOnlyWhenTheRulesFoundNoLinesAndTheShopHasIt(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.TextLayer = fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}
	ai := &fakeAI{res: procurementDomain.DocumentExtractionResult{SupplierName: "Beispiel GmbH",
		LineItems: []procurementDomain.ExtractedLineItem{{RawDescription: "Toner", Quantity: 1, UnitCostMinorUnits: 2500, LineType: procurementDomain.LineItemTypeProduct}}}}
	w.deps.AI = ai

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, 1, ai.calls)
	d := w.docs.docs["doc-1"]
	require.Len(t, d.Lines, 1)
	assert.Equal(t, "Toner", d.Lines[0].Description)
	rec := w.recs.recs["doc-1"]
	assert.Equal(t, "ai", rec.Source)
	assert.Equal(t, incoming.MarkUnsure, rec.Marks[incoming.FieldLines])

	w2 := newWorld(t, pdf(), []byte("%PDF-1.4"))
	ai2 := &fakeAI{}
	w2.deps.AI = ai2
	require.NoError(t, NewReader(w2.deps).Read(shopCtx(), "doc-1"))
	assert.Zero(t, ai2.calls, "a good reading never goes to the AI model")
}

func TestRead_AIReadsTheBestReadingAndMayNameTheSupplier(t *testing.T) {
	const garbled, clear = "Bed lik Fat\n~~ 6x9 ^^\n", "DICKO\nKassabon\nTotaal 30,25\n12-05-2026 10:11\n"
	w := newWorld(t, incoming.Attachment{ID: "a1", URL: "u", ContentType: "image/jpeg"}, []byte("jpg"))
	w.deps.OCR = &fakeOCR{text: ocr.Text{Text: garbled, Method: "ocr", Alternatives: []ocr.Reading{{Text: clear}}}}
	ai := &fakeAI{res: procurementDomain.DocumentExtractionResult{SupplierName: "Example Drinks"}}
	w.deps.AI = ai

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, clear, ai.got.ExtractedText, "not the first reading, which is garbled")
	rec := w.recs.recs["doc-1"]
	assert.Equal(t, "Example Drinks", rec.Supplier.Name, "a name only one reading read is not held on to")
	assert.Equal(t, "ai", rec.Source)
}

func TestRead_AIDoesNotReplaceANameTheRulesAreSureOf(t *testing.T) {
	const text = "Voorbeeld Dranken B.V.\nKassabon\nTotaal 30,25\n12-05-2026 10:11\n"
	w := newWorld(t, incoming.Attachment{ID: "a1", URL: "u", ContentType: "image/jpeg"}, []byte("jpg"))
	w.deps.OCR = &fakeOCR{text: ocr.Text{Text: text, Method: "ocr", Alternatives: []ocr.Reading{{Text: "DICKO\n"}}}}
	w.deps.AI = &fakeAI{res: procurementDomain.DocumentExtractionResult{SupplierName: "Something Else"}}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, "Voorbeeld Dranken B.V.", w.recs.recs["doc-1"].Supplier.Name)
}

// goodReceipt reads fine, lines and all, but its name is noise nothing backs:
// no supplier of the shop has it and the receipt gives no VAT number, KVK
// number or IBAN (GitHub issue 123).
const goodReceipt = `Xq Rtvlm Pqo
Kassabon
Datum: 12-05-2026

Omschrijving              Aantal    Prijs     Totaal
Printer paper                  2    50,00     100,00

Subtotaal                                     100,00
BTW 21%                                        21,00
Totaal                                        121,00
`

func TestRead_AIOnlyNamesTheSupplierOfAGoodReadingWhenNothingBacksTheName(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	d := w.docs.docs["doc-1"]
	d.Kind = incoming.Receipt
	w.docs.docs["doc-1"] = d
	w.deps.TextLayer = fakeText{text: goodReceipt}
	ai := &fakeAI{res: procurementDomain.DocumentExtractionResult{SupplierName: "Example Office Supplies",
		LineItems: []procurementDomain.ExtractedLineItem{{RawDescription: "Toner", Quantity: 1, UnitCostMinorUnits: 2500}}}}
	w.deps.AI = ai

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, 1, ai.calls, "an unbacked name goes to the AI model even when the lines read fine")
	rec := w.recs.recs["doc-1"]
	assert.Equal(t, "Example Office Supplies", rec.Supplier.Name)
	got := w.docs.docs["doc-1"]
	require.Len(t, got.Lines, 1, "the lines the rules read stay")
	assert.Equal(t, "Printer paper", got.Lines[0].Description)
	assert.Equal(t, int64(12100), got.Totals().Gross)
	assert.Equal(t, incoming.MarkRead, rec.Marks[incoming.FieldLines])
}

func TestRead_AIIsNotAskedForANameSomethingBacks(t *testing.T) {
	for name, text := range map[string]string{
		"a known supplier": strings.Replace(goodReceipt, "Xq Rtvlm Pqo", "Beispiel GmbH", 1),
		"an IBAN":          strings.Replace(goodReceipt, "Kassabon", "Kassabon\nIBAN NL02ABNA0123456789", 1),
		"a VAT number":     strings.Replace(goodReceipt, "Kassabon", "Kassabon\nBTW-nr NL001234560B01", 1),
		"a KVK number":     strings.Replace(goodReceipt, "Kassabon", "Kassabon\nKvK 12345678", 1),
		"a legal form":     strings.Replace(goodReceipt, "Xq Rtvlm Pqo", "Voorbeeld Kantoor B.V.", 1),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, pdf(), []byte("%PDF-1.4"))
			d := w.docs.docs["doc-1"]
			d.Kind = incoming.Receipt
			w.docs.docs["doc-1"] = d
			w.deps.TextLayer = fakeText{text: text}
			ai := &fakeAI{res: procurementDomain.DocumentExtractionResult{SupplierName: "Something Else"}}
			w.deps.AI = ai

			require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

			assert.Zero(t, ai.calls)
			assert.NotEqual(t, "Something Else", w.recs.recs["doc-1"].Supplier.Name)
		})
	}
}

func TestRead_LogsWhatTheAIDid(t *testing.T) {
	const text = "Voorbeeld Dranken B.V.\nTe betalen: 30,25\n"
	for name, tc := range map[string]struct {
		ai   procurementDomain.AIParserResolver
		want string
	}{
		"nothing set up":       {noAI{}, "no AI connection"},
		"a broken connection":  {&fakeAI{resolveErr: errors.New("cannot decrypt key")}, "cannot decrypt key"},
		"a model that read it": {&fakeAI{res: procurementDomain.DocumentExtractionResult{LineItems: []procurementDomain.ExtractedLineItem{{RawDescription: "Toner", Quantity: 1, UnitCostMinorUnits: 2500}}}}, "1 lines"},
		"a model that did not": {&fakeAI{}, "0 lines"},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			log.SetOutput(&out)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })
			w := newWorld(t, pdf(), []byte("%PDF-1.4"))
			w.deps.TextLayer = fakeText{text: text}
			w.deps.AI = tc.ai

			require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

			assert.Contains(t, out.String(), tc.want)
			assert.NotContains(t, out.String(), "Dranken", "no content of the document")
			assert.NotContains(t, out.String(), "Toner", "no content of the document")
		})
	}
}

func TestRead_MissingFileIsAFailedReading(t *testing.T) {
	w := newWorld(t, pdf(), nil)
	delete(w.files, "mem://scan")

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, incoming.ReadFailed, w.recs.recs["doc-1"].Status)
	assert.Equal(t, CodeFileUnavailable, w.recs.recs["doc-1"].ErrorCode)
}

func TestRead_ABookedDocumentIsLeftAlone(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	d := w.docs.docs["doc-1"]
	d.Status = incoming.Booked
	w.docs.docs["doc-1"] = d

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))
	assert.Empty(t, w.recs.recs)
}

func readFixture(p string) ([]byte, error) { return os.ReadFile(p) }

func TestRead_KeepsWhatTheAIReadApart(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.TextLayer = fakeText{text: "Voorbeeld Dranken B.V.\nFactuurdatum 12-05-2026\nTe betalen: 30,25\n"}
	w.deps.AI = &fakeAI{res: procurementDomain.DocumentExtractionResult{LineItems: []procurementDomain.ExtractedLineItem{{RawDescription: "Toner", Quantity: 1, UnitCostMinorUnits: 3025}}}}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	rec := w.recs.recs["doc-1"]
	assert.Equal(t, "ai", rec.Origins[incoming.FieldLines].Source)
	require.Len(t, rec.LineOrigins, 1)
	assert.Equal(t, "ai", rec.LineOrigins[0].Source)
	assert.Equal(t, "text", rec.Origins[incoming.FieldDocumentDate].Source)
}

// Reading again a draft whose lines the user typed proposes the file's
// lines as a choice instead of keeping or overwriting the user's silently.
func TestRead_AgainOffersOtherLinesAsAChoice(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	d := w.docs.docs["doc-1"]
	d.Lines = []incoming.Line{{Description: "Old line", QuantityMilli: 1000, UnitPriceMinor: 500}}
	w.docs.docs["doc-1"] = d
	before := time.Date(2026, 5, 19, 0, 0, 0, 0, time.UTC)
	rec := incoming.NewRecognition(d, before)
	rec.ReadAt = &before
	rec.Touch(incoming.FieldLines)
	w.recs.recs["doc-1"] = *rec

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	got := w.docs.docs["doc-1"]
	require.Len(t, got.Lines, 1)
	assert.Equal(t, "Old line", got.Lines[0].Description)
	c := w.recs.recs["doc-1"].LineChoice
	require.NotNil(t, c)
	require.Len(t, c.Lines, 1)
	assert.Equal(t, "Printer paper", c.Lines[0].Description)
	assert.Equal(t, int64(12100), c.Totals().Gross)
}

// #180: a good reading whose name nothing backs asks the AI model for the
// supplier only, not for a full extraction.
func TestRead_AnUnbackedNameAsksTheAIForTheSupplierOnly(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	d := w.docs.docs["doc-1"]
	d.Kind = incoming.Receipt
	w.docs.docs["doc-1"] = d
	w.deps.TextLayer = fakeText{text: goodReceipt}
	ai := &fakeAI{res: procurementDomain.DocumentExtractionResult{SupplierName: "Example Office Supplies"}}
	w.deps.AI = ai

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	require.Equal(t, 1, ai.calls)
	assert.True(t, ai.got.SupplierOnly, "only the supplier is asked for")
}

func TestRead_AReadingWithoutLinesAsksTheAIForEverything(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.TextLayer = fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}
	ai := &fakeAI{}
	w.deps.AI = ai

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	require.Equal(t, 1, ai.calls)
	assert.False(t, ai.got.SupplierOnly)
	assert.Equal(t, 1, w.recs.recs["doc-1"].AIReads, "the ask is counted on the document")
}

// #180: reading a document again asks the AI model at most
// incoming.MaxAIReads times; after that the rules' reading stands.
func TestRead_AsksTheAIAtMostMaxAIReadsTimesPerDocument(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.TextLayer = fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}
	ai := &fakeAI{}
	w.deps.AI = ai

	for i := 0; i < incoming.MaxAIReads+2; i++ {
		rec := w.recs.recs["doc-1"]
		rec.DocumentID, rec.Status = "doc-1", incoming.ReadPending
		w.recs.recs["doc-1"] = rec
		w.deps.DB = mockDB(t)
		require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))
	}

	assert.Equal(t, incoming.MaxAIReads, ai.calls)
	assert.Equal(t, incoming.MaxAIReads, w.recs.recs["doc-1"].AIReads)
	assert.Equal(t, incoming.ReadDone, w.recs.recs["doc-1"].Status, "the reading still finishes without the AI")
}

func TestRead_NoAIConnectionIsNotCountedAsAnAsk(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.TextLayer = fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Zero(t, w.recs.recs["doc-1"].AIReads)
}

// QA3 (#210): the AI read is taken before the AI is asked and given back
// when it was not asked after all, also when the reading was finished by
// another reader meanwhile.
func TestRead_TakesTheAIReadFirstAndGivesItBackWhenNotAsked(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.recs.recs["doc-1"] = incoming.Recognition{DocumentID: "doc-1", Status: incoming.ReadPending, AIReads: 1}
	ai := &fakeAI{}
	w.deps.AI = ai
	w.deps.TextLayer = textThen{fakeText: fakeText{text: invoiceText}, then: func() {
		assert.Equal(t, 2, w.recs.recs["doc-1"].AIReads, "taken before the file is read")
	}}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Zero(t, ai.calls, "the rules read it well")
	assert.Equal(t, 1, w.recs.recs["doc-1"].AIReads, "given back")
	assert.Equal(t, incoming.ReadDone, w.recs.recs["doc-1"].Status)
}

func TestRead_AnAskCountsEvenWhenAnotherReaderFinishedFirst(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.recs.recs["doc-1"] = incoming.Recognition{DocumentID: "doc-1", Status: incoming.ReadPending, AIReads: 1}
	ai := &fakeAI{}
	w.deps.AI = ai
	w.deps.TextLayer = textThen{fakeText: fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}, then: func() {
		rec := w.recs.recs["doc-1"]
		rec.Status = incoming.ReadDone
		w.recs.recs["doc-1"] = rec
	}}

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Equal(t, 1, ai.calls)
	assert.Equal(t, 2, w.recs.recs["doc-1"].AIReads, "the ask is counted though the other reading stands")
}

// QA4 (#224): a reader that crashed after taking the last AI read left it
// reserved. Older than incoming.AIReadReservationTimeout, the next reading
// gives it back in its first transaction and may ask the AI; younger, the
// other reader may still be at work and the cap stands.
func TestRead_GivesBackAnAIReadAReaderThatCrashedLeftReserved(t *testing.T) {
	for _, tc := range []struct {
		name  string
		age   time.Duration
		calls int
	}{
		{"stale", incoming.AIReadReservationTimeout + time.Minute, 1},
		{"a reader may still be at work", incoming.AIReadReservationTimeout - time.Minute, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t, pdf(), []byte("%PDF-1.4"))
			reservedAt := w.deps.Now().Add(-tc.age)
			w.recs.recs["doc-1"] = incoming.Recognition{DocumentID: "doc-1", Status: incoming.ReadPending,
				AIReads: incoming.MaxAIReads, AIReadReservations: []incoming.AIReadReservation{{ID: "other", At: reservedAt}}}
			w.deps.TextLayer = fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}
			ai := &fakeAI{}
			w.deps.AI = ai

			require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

			assert.Equal(t, tc.calls, ai.calls)
			rec := w.recs.recs["doc-1"]
			assert.Equal(t, incoming.MaxAIReads, rec.AIReads)
			assert.Equal(t, incoming.ReadDone, rec.Status)
			if tc.calls == 1 {
				assert.Empty(t, rec.AIReadReservations, "the stale reservation is gone and this read's ended")
			} else {
				assert.Equal(t, []incoming.AIReadReservation{{ID: "other", At: reservedAt}}, rec.AIReadReservations, "the other reader's reservation stands")
			}
		})
	}
}

// A finished read ends its reservation, asked or not: nothing is left for
// a later reading to give back.
func TestRead_EndsItsReservation(t *testing.T) {
	for _, text := range []string{invoiceText, "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"} {
		w := newWorld(t, pdf(), []byte("%PDF-1.4"))
		w.deps.TextLayer = fakeText{text: text}
		ai := &fakeAI{}
		w.deps.AI = ai

		require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

		rec := w.recs.recs["doc-1"]
		assert.Equal(t, ai.calls, rec.AIReads)
		assert.Empty(t, rec.AIReadReservations)
	}
}

// QA5 (#232), QA6 (#239): reader A takes the last AI read, then its file
// takes so long to read that A's time for the AI (incoming.AIReadTimeout
// from its reservation) is up: A does not ask. Meanwhile reader B gives
// A's reservation back as stale, takes it and asks the AI. A ending ends
// only its own reservation: B's stands, so reader C cannot ask while B
// is still asking. The AI is never asked more than incoming.MaxAIReads
// times.
func TestRead_ASlowReaderLeavesTheNextReadersReservationAlone(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.recs.recs["doc-1"] = incoming.Recognition{DocumentID: "doc-1", Status: incoming.ReadPending, AIReads: incoming.MaxAIReads - 1}
	const text = "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"
	w.deps.TextLayer = fakeText{text: text}
	ai := &gatedAI{asking: make(chan string), answer: map[string]chan struct{}{"B": make(chan struct{})}}
	start := w.deps.Now()
	reader := func(name string, after time.Duration) Deps {
		d := w.deps
		d.DB, d.AI = mockDB(t), ai.as(name)
		d.Now = func() time.Time { return start.Add(after) }
		return d
	}
	late := incoming.AIReadReservationTimeout + time.Minute
	readB, readC := reader("B", late), reader("C", late)
	pending := func() {
		rec := w.recs.recs["doc-1"]
		rec.Status = incoming.ReadPending
		w.recs.recs["doc-1"] = rec
	}

	doneB := make(chan error)
	var aNow atomic.Int64
	depsA := reader("A", 0)
	depsA.Now = func() time.Time { return start.Add(time.Duration(aNow.Load())) }
	depsA.TextLayer = textThen{fakeText: fakeText{text: text}, then: func() {
		// A's file is slow to read: by the time it is read, A's time
		// for the AI is up and B finds A's reservation stale.
		aNow.Store(int64(incoming.AIReadTimeout + time.Minute))
		go func() { doneB <- NewReader(readB).Read(shopCtx(), "doc-1") }()
		require.Equal(t, "B", <-ai.asking, "A's reservation is stale: B may ask")
	}}

	require.NoError(t, NewReader(depsA).Read(shopCtx(), "doc-1"))
	rec := w.recs.recs["doc-1"]
	require.Len(t, rec.AIReadReservations, 1, "B's reservation is intact")
	assert.Equal(t, start.Add(late), rec.AIReadReservations[0].At)

	pending()
	require.NoError(t, NewReader(readC).Read(shopCtx(), "doc-1"))
	assert.Equal(t, 1, ai.calls, "A's time was up and C may not ask while B is asking")

	close(ai.answer["B"])
	require.NoError(t, <-doneB)
	rec = w.recs.recs["doc-1"]
	assert.Empty(t, rec.AIReadReservations)
	assert.Equal(t, incoming.MaxAIReads, rec.AIReads, "the cap holds")
}

// QA5 (#232): the AI is given incoming.AIReadTimeout, less than a
// reservation may stand, so a slow AI does not outlive its reservation.
func TestRead_GivesTheAILessTimeThanTheReservationStands(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	w.deps.TextLayer = fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}
	ai := &deadlineAI{}
	w.deps.AI = ai

	before := time.Now()
	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	require.True(t, ai.has, "the AI call has a deadline")
	assert.WithinDuration(t, before.Add(incoming.AIReadTimeout), ai.deadline, time.Minute)
}

// QA6 (#239): the AI's time counts from the reservation, not from the
// ask: the time the file took to read is taken off it.
func TestRead_TheAIsTimeCountsFromTheReservation(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	start := w.deps.Now()
	var now atomic.Int64
	w.deps.Now = func() time.Time { return start.Add(time.Duration(now.Load())) }
	const reading = 4 * time.Minute
	w.deps.TextLayer = textThen{fakeText: fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}, then: func() { now.Store(int64(reading)) }}
	ai := &deadlineAI{}
	w.deps.AI = ai

	before := time.Now()
	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	require.True(t, ai.has, "the AI call has a deadline")
	assert.WithinDuration(t, before.Add(incoming.AIReadTimeout-reading), ai.deadline, 30*time.Second)
}

// QA6 (#239): a file read so slowly that the AI's time is up when it is
// read does not ask the AI, and gives its reservation back.
func TestRead_NoAIOnceItsTimeIsUp(t *testing.T) {
	w := newWorld(t, pdf(), []byte("%PDF-1.4"))
	start := w.deps.Now()
	var now atomic.Int64
	w.deps.Now = func() time.Time { return start.Add(time.Duration(now.Load())) }
	w.deps.TextLayer = textThen{fakeText: fakeText{text: "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n"}, then: func() { now.Store(int64(incoming.AIReadTimeout)) }}
	ai := &fakeAI{}
	w.deps.AI = ai

	require.NoError(t, NewReader(w.deps).Read(shopCtx(), "doc-1"))

	assert.Zero(t, ai.calls)
	rec := w.recs.recs["doc-1"]
	assert.Zero(t, rec.AIReads, "the read is given back")
	assert.Empty(t, rec.AIReadReservations)
	assert.Equal(t, incoming.ReadDone, rec.Status)
}

// gatedAI is an AI connection shared by readers: each, by name, tells it
// is asking and waits for its answer.
type gatedAI struct {
	asking chan string
	answer map[string]chan struct{}
	mu     sync.Mutex
	calls  int
}

func (g *gatedAI) as(name string) procurementDomain.AIParserResolver { return gatedAs{g, name} }

type gatedAs struct {
	g    *gatedAI
	name string
}

func (a gatedAs) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) { return a, nil }
func (a gatedAs) ExtractLineItems(ctx context.Context, _ procurementDomain.DocumentInput) (procurementDomain.DocumentExtractionResult, error) {
	a.g.mu.Lock()
	a.g.calls++
	a.g.mu.Unlock()
	a.g.asking <- a.name
	select {
	case <-a.g.answer[a.name]:
	case <-ctx.Done():
		return procurementDomain.DocumentExtractionResult{}, ctx.Err()
	}
	return procurementDomain.DocumentExtractionResult{}, nil
}

// deadlineAI keeps the deadline it was asked with.
type deadlineAI struct {
	deadline time.Time
	has      bool
}

func (f *deadlineAI) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) {
	return f, nil
}
func (f *deadlineAI) ExtractLineItems(ctx context.Context, _ procurementDomain.DocumentInput) (procurementDomain.DocumentExtractionResult, error) {
	f.deadline, f.has = ctx.Deadline()
	return procurementDomain.DocumentExtractionResult{}, nil
}

// textThen reads like fakeText and runs then first: what happens while
// the file is read, outside the transactions.
type textThen struct {
	fakeText
	then func()
}

func (f textThen) ExtractText(data []byte) (string, error) {
	f.then()
	return f.fakeText.ExtractText(data)
}
