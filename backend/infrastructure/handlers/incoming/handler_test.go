package incoming_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
)

func init() { gin.SetMode(gin.TestMode) }

var day = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)

type fakeSvc struct {
	docs        map[string]incoming.Document
	err         error
	created     []appincoming.Upload
	createdKind incoming.Kind
	updated     appincoming.UpdateInput
	deleted     []string
	file        *appincoming.File
	dups        []incoming.Duplicate
	deliveries  []incoming.Delivery
	// usedSupplier is the supplier_id supplier-from-reading was given.
	usedSupplier *string
	// choice is the reading's line choice; choseReading what was chosen.
	choice       *incoming.LineChoice
	choseReading *bool
	// thumb is the thumbnail answered; thumbErr fails it.
	thumb    *appincoming.File
	thumbErr error
	// stored answers an upload with that document, stored already.
	stored string
	// pairs are the suspected duplicates; merged the last merge (keep,
	// drop), mergeErr refuses it.
	pairs    []incoming.Pair
	merged   [2]string
	mergeErr error
	// apart is the last pair marked not duplicates; apartErr refuses it.
	apart    [2]string
	apartErr error
}

func (f *fakeSvc) doc(id string) (*incoming.Document, error) {
	if f.err != nil {
		return nil, f.err
	}
	d, ok := f.docs[id]
	if !ok {
		return nil, incoming.ErrNotFound
	}
	return &d, nil
}

func (f *fakeSvc) Upload(_ context.Context, kind incoming.Kind, _ string, u []appincoming.Upload) (*incoming.Document, bool, error) {
	f.createdKind, f.created = kind, u
	if !kind.Valid() {
		return nil, false, incoming.ErrInvalidKind
	}
	if f.stored != "" {
		d, err := f.doc(f.stored)
		return d, true, err
	}
	return &incoming.Document{ID: "new", Kind: kind, Status: incoming.Draft, Currency: "EUR"}, false, nil
}
func (f *fakeSvc) SuspectedDuplicates(context.Context) ([]incoming.Pair, error) {
	return f.pairs, f.err
}
func (f *fakeSvc) MarkNotDuplicate(_ context.Context, id, otherID string) error {
	if f.apartErr != nil {
		return f.apartErr
	}
	f.apart = [2]string{id, otherID}
	return nil
}
func (f *fakeSvc) Merge(_ context.Context, keepID, dropID string) (*incoming.Document, error) {
	if f.mergeErr != nil {
		return nil, f.mergeErr
	}
	f.merged = [2]string{keepID, dropID}
	return f.doc(keepID)
}
func (f *fakeSvc) Update(_ context.Context, id string, in appincoming.UpdateInput) (*incoming.Document, error) {
	f.updated = in
	return f.doc(id)
}
func (f *fakeSvc) SetExchangeRate(_ context.Context, id string, micros *int64) (*incoming.Document, error) {
	d, err := f.doc(id)
	if d != nil {
		d.FXRateMicros = micros
	}
	return d, err
}

func (f *fakeSvc) Book(_ context.Context, id string) (*incoming.Document, error) {
	if id == "booked" {
		return nil, incoming.ErrNotDraft
	}
	return f.doc(id)
}
func (f *fakeSvc) Unbook(_ context.Context, id string) (*incoming.Document, error) { return f.doc(id) }
func (f *fakeSvc) Delete(_ context.Context, id string) error {
	if id == "booked" {
		return incoming.ErrNotDraft
	}
	f.deleted = append(f.deleted, id)
	return nil
}
func (f *fakeSvc) IgnoreSender(_ context.Context, id string) error {
	switch id {
	case "booked":
		return incoming.ErrNotDraft
	case "uploaded":
		return incoming.ErrNotMailed
	}
	if _, err := f.doc(id); err != nil {
		return err
	}
	f.deleted = append(f.deleted, id)
	return nil
}
func (f *fakeSvc) Get(_ context.Context, id string) (*incoming.Document, error) { return f.doc(id) }
func (f *fakeSvc) List(context.Context, incoming.Filter, incoming.PaymentState) ([]appincoming.Listed, error) {
	return []appincoming.Listed{{Document: f.docs["d1"], PossibleDuplicate: true}}, nil
}
func (f *fakeSvc) Duplicates(context.Context, string) ([]incoming.Duplicate, error) {
	return f.dups, nil
}
func (f *fakeSvc) RecordPayment(_ context.Context, id string, _ appincoming.PaymentInput) (*incoming.Document, error) {
	return f.doc(id)
}
func (f *fakeSvc) DeletePayment(_ context.Context, id, _ string) (*incoming.Document, error) {
	return f.doc(id)
}
func (f *fakeSvc) AddAttachment(_ context.Context, id string, u appincoming.Upload) (*incoming.Document, error) {
	f.created = []appincoming.Upload{u}
	return f.doc(id)
}
func (f *fakeSvc) DeleteAttachment(_ context.Context, id, _ string) (*incoming.Document, error) {
	return f.doc(id)
}
func (f *fakeSvc) Attachment(context.Context, string, string) (*appincoming.File, error) {
	if f.file == nil {
		return nil, incoming.ErrAttachmentNotFound
	}
	return f.file, nil
}

func (f *fakeSvc) Thumbnail(_ context.Context, id string) (*appincoming.File, error) {
	if _, err := f.doc(id); err != nil {
		return nil, err
	}
	if f.thumbErr != nil {
		return nil, f.thumbErr
	}
	return f.thumb, nil
}

func newFake() *fakeSvc {
	due := day.AddDate(0, 0, 14)
	return &fakeSvc{docs: map[string]incoming.Document{"d1": {
		ID: "d1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, SupplierID: ptr("sup-1"), SupplierName: "Beispiel GmbH",
		Reference: "F-1", DocumentDate: &day, DueDate: &due, Currency: "EUR",
		Lines:       []incoming.Line{{ID: "l1", Description: "Paper", QuantityMilli: 2000, UnitPriceMinor: 1000, VATCodeID: ptr("p21"), VATRateBasisPoints: 2100}},
		Payments:    []incoming.Payment{{ID: "p1", PaidOn: day, AmountMinor: 420}},
		Attachments: []incoming.Attachment{{ID: "a1", FileName: "f.pdf", ContentType: "application/pdf", SizeBytes: 9, URL: "secret://x"}},
	}}}
}

func ptr(s string) *string { return &s }

func router(svc *fakeSvc) *gin.Engine {
	r := gin.New()
	genincoming.RegisterHandlers(r.Group("/api/v1"), incominghandler.NewHandler(svc).WithClock(func() time.Time { return day }))
	return r
}

func do(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func multipartReq(r *gin.Engine, path string, fields map[string]string, files map[string]string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for name, content := range files {
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestGet_KeepsSelfAssessedVATOutOfTheGross(t *testing.T) {
	svc := newFake()
	d := svc.docs["d1"]
	d.Lines = append(d.Lines, incoming.Line{ID: "l2", Description: "From the EU", QuantityMilli: 1000, UnitPriceMinor: 1000,
		VATCodeID: ptr("eu21"), VATRateBasisPoints: 2100, SelfAssessed: true})
	svc.docs["d1"] = d
	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genincoming.IncomingDocumentResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	got := resp.Data
	assert.Equal(t, int64(420), got.Totals.VatMinor)
	assert.Equal(t, int64(210), got.Totals.SelfAssessedVatMinor)
	assert.Equal(t, int64(3420), got.Totals.GrossMinor)
	require.Len(t, got.Totals.ByRate, 2)
	assert.True(t, *got.Totals.ByRate[1].SelfAssessed)
	assert.Equal(t, int64(3000), got.Settlement.BalanceMinor)
}

func TestList_ShowsTotalsStateAndDuplicateMark(t *testing.T) {
	w := do(router(newFake()), http.MethodGet, "/api/v1/incoming-documents?kind=purchase_invoice", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genincoming.IncomingDocumentListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	d := resp.Data[0]
	assert.True(t, d.PossibleDuplicate)
	assert.Equal(t, int64(2420), d.Totals.GrossMinor)
	assert.Equal(t, int64(2000), d.Lines[0].AmountMinor)
	assert.Equal(t, genincoming.PartlyPaid, *d.Settlement.State)
	assert.Equal(t, int64(2000), d.Settlement.BalanceMinor)
	assert.Equal(t, "Beispiel GmbH", *d.SupplierName)
	assert.NotContains(t, w.Body.String(), "secret://", "storage urls stay inside")
}

func TestCreate_TakesSeveralFiles(t *testing.T) {
	svc := newFake()
	w := multipartReq(router(svc), "/api/v1/incoming-documents", map[string]string{"kind": "receipt"}, map[string]string{"a.pdf": "%PDF-1", "b.png": "png"})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, incoming.Receipt, svc.createdKind)
	assert.Len(t, svc.created, 2)
}

func TestCreate_UnknownKindIs422(t *testing.T) {
	w := multipartReq(router(newFake()), "/api/v1/incoming-documents", map[string]string{"kind": "memo"}, nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMING_INVALID_KIND")
}

func TestCreate_RefusesAFileOver10MB(t *testing.T) {
	w := multipartReq(router(newFake()), "/api/v1/incoming-documents", map[string]string{"kind": "receipt"}, map[string]string{"big.pdf": strings.Repeat("x", incoming.MaxFileBytes+1)})
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
}

func TestUpdate_PassesTheFields(t *testing.T) {
	svc := newFake()
	w := do(router(svc), http.MethodPut, "/api/v1/incoming-documents/d1", map[string]any{
		"kind": "receipt", "currency": "EUR", "reference": "R-1", "document_date": "2026-03-01", "prices_include_tax": true,
		"lines": []map[string]any{{"description": "Coffee", "quantity_milli": 1000, "unit_price_minor": 350, "vat_code_id": "p9", "ledger_account_id": "acc"}},
	})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, incoming.Receipt, svc.updated.Kind)
	assert.True(t, svc.updated.PricesIncludeTax)
	assert.Equal(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), *svc.updated.DocumentDate)
	assert.Equal(t, "acc", *svc.updated.Lines[0].LedgerAccountID)
}

func TestErrors(t *testing.T) {
	r := router(newFake())
	assert.Equal(t, http.StatusNotFound, do(r, http.MethodGet, "/api/v1/incoming-documents/nope", nil).Code)
	assert.Equal(t, http.StatusConflict, do(r, http.MethodPost, "/api/v1/incoming-documents/booked/book", nil).Code)
	assert.Equal(t, http.StatusConflict, do(r, http.MethodDelete, "/api/v1/incoming-documents/booked", nil).Code)

	svc := newFake()
	svc.err = incoming.ErrCategoryNotCost
	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "LINE_CATEGORY_NOT_COST")
}

func TestBulk_EachOnItsOwn(t *testing.T) {
	svc := newFake()
	w := do(router(svc), http.MethodPost, "/api/v1/incoming-documents/bulk/delete", map[string]any{"ids": []string{"d1", "booked"}})

	require.Equal(t, http.StatusOK, w.Code)
	var resp genincoming.BulkResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Data[0].Ok)
	assert.False(t, resp.Data[1].Ok)
	assert.Equal(t, "INCOMING_NOT_DRAFT", *resp.Data[1].ErrorCode)
	assert.Equal(t, []string{"d1"}, svc.deleted)
}

func TestAttachment_InlineOnlyForShownTypes(t *testing.T) {
	svc := newFake()
	svc.file = &appincoming.File{Name: "factuur.pdf", ContentType: "application/pdf", Data: []byte("%PDF")}
	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1/attachments/a1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "inline")
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))

	svc.file = &appincoming.File{Name: "ubl.xml", ContentType: "application/xml", Data: []byte("<x/>")}
	w = do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1/attachments/a1", nil)
	assert.Equal(t, "application/octet-stream", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "attachment")
}

func TestThumbnail_IsAPrivateJPEG(t *testing.T) {
	svc := newFake()
	svc.thumb = &appincoming.File{Name: "thumbnail.jpg", ContentType: "image/jpeg", Data: []byte("\xff\xd8\xff jpeg")}

	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1/thumbnail", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "image/jpeg", w.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, w.Header().Get("Cache-Control"), "private")
	assert.Equal(t, svc.thumb.Data, w.Body.Bytes())
}

func TestThumbnail_Refusals(t *testing.T) {
	for _, c := range []struct {
		name string
		id   string
		err  error
		code int
	}{
		{"unknown document", "nope", nil, http.StatusNotFound},
		{"no file to picture", "d1", incoming.ErrNoThumbnail, http.StatusNotFound},
		{"renderer down", "d1", incoming.ErrThumbnailUnavailable, http.StatusServiceUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc := newFake()
			svc.thumbErr = c.err

			w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/"+c.id+"/thumbnail", nil)

			assert.Equal(t, c.code, w.Code)
			assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
		})
	}
}

func TestDuplicates(t *testing.T) {
	svc := newFake()
	svc.dups = []incoming.Duplicate{{Document: svc.docs["d1"], Reasons: []incoming.Reason{incoming.SameFile, incoming.SameAmount}}}
	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1/duplicates", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var resp genincoming.DuplicateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, []genincoming.DuplicateReason{genincoming.SameFile, genincoming.SameAmount}, resp.Data[0].Reasons)
	assert.Equal(t, int64(2420), resp.Data[0].GrossMinor)
}

func (f *fakeSvc) Deliveries(_ context.Context, id string) ([]incoming.Delivery, error) {
	if _, err := f.doc(id); err != nil {
		return nil, err
	}
	return f.deliveries, nil
}

func (f *fakeSvc) SetDelivery(_ context.Context, id string, in appincoming.DeliveryInput) (*incoming.Document, error) {
	if in.DeliveryID != nil && *in.DeliveryID == "other" {
		return nil, incoming.ErrUnknownDelivery
	}
	d, err := f.doc(id)
	if err != nil {
		return nil, err
	}
	d.DeliveryID = in.DeliveryID
	return d, nil
}

func TestDeliveries_ListsTheOrdersDeliveries(t *testing.T) {
	svc := newFake()
	arrived := day
	svc.deliveries = []incoming.Delivery{{ID: "b1", ArrivedAt: &arrived, Quantity: 60, Value: 60000, InvoiceIDs: []string{"d1"}}}

	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1/deliveries", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genincoming.DeliveryListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data, 1)
	assert.Equal(t, "b1", resp.Data[0].Id)
	assert.Equal(t, int64(60000), resp.Data[0].ValueMinor)
	assert.Equal(t, []string{"d1"}, resp.Data[0].InvoiceIds)
}

func TestSetDelivery_LinksAndUnknownIs422(t *testing.T) {
	r := router(newFake())

	w := do(r, http.MethodPut, "/api/v1/incoming-documents/d1/delivery", map[string]any{"delivery_id": "b1"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genincoming.IncomingDocumentResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data.DeliveryId)
	assert.Equal(t, "b1", *resp.Data.DeliveryId)

	w = do(r, http.MethodPut, "/api/v1/incoming-documents/d1/delivery", map[string]any{"delivery_id": "other"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "INCOMING_UNKNOWN_DELIVERY")
}
