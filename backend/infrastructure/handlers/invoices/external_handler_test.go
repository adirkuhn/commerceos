package invoices_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
)

func (s *stubService) RecordExternal(_ context.Context, in appinvoices.ExternalInput, file *appinvoices.Upload) (*invoices.Invoice, error) {
	s.ext, s.upload = in, file
	return s.result("recordExternal")
}

func (s *stubService) UpdateExternal(_ context.Context, id string, in appinvoices.ExternalInput, file *appinvoices.Upload, drop bool) (*invoices.Invoice, error) {
	s.gotID, s.ext, s.upload, s.dropFile = id, in, file, drop
	return s.result("updateExternal")
}

func (s *stubService) DeleteExternal(_ context.Context, id string) error {
	s.gotID = id
	_, err := s.result("deleteExternal")
	return err
}

func (s *stubService) ExternalOriginal(_ context.Context, id string) (*appinvoices.Original, error) {
	s.gotID = id
	if _, err := s.result("original"); err != nil {
		return nil, err
	}
	return s.original, nil
}

// form posts the external invoice as the API takes it: its fields as JSON
// and the original, if any.
func form(t *testing.T, s *stubService, method, path string, fields map[string]any, file []byte, extra map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if fields != nil {
		j, err := json.Marshal(fields)
		require.NoError(t, err)
		require.NoError(t, mw.WriteField("invoice", string(j)))
	}
	for k, v := range extra {
		require.NoError(t, mw.WriteField(k, v))
	}
	if file != nil {
		fw, err := mw.CreateFormFile("file", "factuur 17.pdf")
		require.NoError(t, err)
		_, _ = fw.Write(file)
	}
	require.NoError(t, mw.Close())
	r := gin.New()
	geninvoices.RegisterHandlers(r.Group("/api/v1"), invoicehandler.NewHandler(s, docs).WithClock(func() time.Time {
		return time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	}))
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func externalFields() map[string]any {
	return map[string]any{
		"number": "OLD-17", "date": "2026-10-01", "due_date": "2026-10-31", "customer_id": "cust-1", "reference": "PO-7",
		"lines": []map[string]any{{"description": "Catering", "quantity_milli": 1000, "unit_price_minor": 10000, "vat_code_id": "vat-21"}},
	}
}

func externalInvoice() invoices.Invoice {
	inv := issued()
	inv.External, inv.Number = true, "OLD-17"
	inv.File = &invoices.ExternalFile{URL: "mem://x", Name: "factuur 17.pdf"}
	return inv
}

func TestRecordExternalInvoice_TakesTheFieldsAndTheOriginal(t *testing.T) {
	s := &stubService{inv: externalInvoice()}

	w := form(t, s, http.MethodPost, "/api/v1/invoices/external", externalFields(), []byte("%PDF-1.4"), nil)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "OLD-17", s.ext.Number)
	assert.Equal(t, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), s.ext.Date)
	assert.Equal(t, time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC), *s.ext.DueDate)
	assert.Equal(t, "cust-1", *s.ext.Draft.CustomerID)
	require.Len(t, s.ext.Draft.Lines, 1)
	assert.Equal(t, int64(10000), s.ext.Draft.Lines[0].UnitPriceMinor)
	require.NotNil(t, s.upload)
	assert.Equal(t, "factuur 17.pdf", s.upload.Name)
	assert.Equal(t, []byte("%PDF-1.4"), s.upload.Data)

	got := decode(t, w)
	assert.True(t, got.External)
	assert.Equal(t, "factuur 17.pdf", *got.FileName)
}

func TestRecordExternalInvoice_WithoutAFile(t *testing.T) {
	s := &stubService{inv: externalInvoice()}

	w := form(t, s, http.MethodPost, "/api/v1/invoices/external", externalFields(), nil, nil)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Nil(t, s.upload)
}

func TestRecordExternalInvoice_BadRequests(t *testing.T) {
	missing := &stubService{}
	w := form(t, missing, http.MethodPost, "/api/v1/invoices/external", nil, nil, nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Empty(t, missing.calls)

	noDate := externalFields()
	delete(noDate, "date")
	w = form(t, missing, http.MethodPost, "/api/v1/invoices/external", noDate, nil, nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Empty(t, missing.calls)
}

func TestRecordExternalInvoice_Errors(t *testing.T) {
	cases := map[error]int{
		invoices.ErrExternalNumberTaken:   http.StatusConflict,
		invoices.ErrNumberTaken:           http.StatusConflict,
		invoices.ErrExternalPaid:          http.StatusConflict,
		invoices.ErrExternalCredited:      http.StatusConflict,
		invoices.ErrExternalFileType:      http.StatusUnprocessableEntity,
		invoices.ErrExternalFileTooLarge:  http.StatusRequestEntityTooLarge,
		invoices.ErrExternalNumberMissing: http.StatusUnprocessableEntity,
		invoices.ErrExternalDueBeforeDate: http.StatusUnprocessableEntity,
	}
	for err, code := range cases {
		w := form(t, &stubService{err: err}, http.MethodPost, "/api/v1/invoices/external", externalFields(), nil, nil)
		assert.Equal(t, code, w.Code, err.Error())
	}
}

func TestUpdateExternalInvoice_CanDropTheOriginal(t *testing.T) {
	s := &stubService{inv: externalInvoice()}

	w := form(t, s, http.MethodPut, "/api/v1/invoices/inv-1/external", externalFields(), nil, map[string]string{"drop_file": "true"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", s.gotID)
	assert.True(t, s.dropFile)
	assert.Nil(t, s.upload)
}

func TestDeleteExternalInvoice(t *testing.T) {
	s := &stubService{}
	w := serve(s, http.MethodDelete, "/api/v1/invoices/inv-1/external", nil)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, []string{"deleteExternal"}, s.calls)

	w = serve(&stubService{err: invoices.ErrNotExternal}, http.MethodDelete, "/api/v1/invoices/inv-1/external", nil)
	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestGetExternalInvoiceOriginal(t *testing.T) {
	s := &stubService{original: &appinvoices.Original{Name: "factuur \"17\".pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")}}

	w := serve(s, http.MethodGet, "/api/v1/invoices/inv-1/original", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "inline")
	assert.Equal(t, "%PDF-1.4", w.Body.String())

	w = serve(&stubService{err: invoices.ErrExternalNoFile}, http.MethodGet, "/api/v1/invoices/inv-1/original", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestListInvoices_External(t *testing.T) {
	s := &stubService{inv: externalInvoice()}
	w := serve(s, http.MethodGet, "/api/v1/invoices?external=true", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, s.filter.External)
	assert.True(t, *s.filter.External)
}

func TestExternalInvoice_PDFRefused(t *testing.T) {
	d := docs.err
	docs.err = invoices.ErrExternalNotHere
	defer func() { docs.err = d }()

	w := serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/pdf", nil)
	assert.Equal(t, http.StatusConflict, w.Code)
}
