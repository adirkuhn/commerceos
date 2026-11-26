package invoices_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
)

func init() { gin.SetMode(gin.TestMode) }

type stubService struct {
	inv      invoices.Invoice
	err      error
	gotInput appinvoices.DraftInput
	gotID    string
	filter   invoices.Filter
	calls    []string
}

func (s *stubService) result(call string) (*invoices.Invoice, error) {
	s.calls = append(s.calls, call)
	if s.err != nil {
		return nil, s.err
	}
	inv := s.inv
	return &inv, nil
}
func (s *stubService) CreateDraft(_ context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.gotInput = in
	return s.result("create")
}
func (s *stubService) UpdateDraft(_ context.Context, id string, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.gotID, s.gotInput = id, in
	return s.result("update")
}
func (s *stubService) Issue(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("issue")
}
func (s *stubService) DeleteDraft(_ context.Context, id string) error {
	s.gotID = id
	_, err := s.result("delete")
	return err
}
func (s *stubService) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("get")
}
func (s *stubService) List(_ context.Context, f invoices.Filter) ([]invoices.Invoice, error) {
	s.filter = f
	if s.err != nil {
		return nil, s.err
	}
	return []invoices.Invoice{s.inv}, nil
}
func (s *stubService) FindBySalesOrder(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("findByOrder")
}
func (s *stubService) FromOrder(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("fromOrder")
}

func vatID() *string { v := "vat-21"; return &v }

func issued() invoices.Invoice {
	issue := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	due := issue.AddDate(0, 0, 14)
	return invoices.Invoice{
		ID: "inv-1", Number: "2026-0001", Status: invoices.Issued, Currency: "EUR", Language: "nl", PaymentTermDays: 14,
		BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}, IssueDate: &issue, DueDate: &due,
		Lines: []invoices.Line{{ID: "l1", Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: vatID(), VATRateBasisPoints: 900}},
	}
}

func serve(s *stubService, method, path string, body any) *httptest.ResponseRecorder {
	r := gin.New()
	geninvoices.RegisterHandlers(r.Group("/api/v1"), invoicehandler.NewHandler(s).WithClock(func() time.Time {
		return time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	}))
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

func decode(t *testing.T, w *httptest.ResponseRecorder) geninvoices.Invoice {
	t.Helper()
	var body geninvoices.InvoiceResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), w.Body.String())
	require.NotNil(t, body.Data)
	return *body.Data
}

func TestGetInvoice_ShowsLinesTotalsAndOverdue(t *testing.T) {
	w := serve(&stubService{inv: issued()}, http.MethodGet, "/api/v1/invoices/inv-1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decode(t, w)
	assert.Equal(t, "2026-0001", got.Number)
	assert.True(t, got.Overdue, "due 15 Nov, today 26 Nov")
	assert.Equal(t, "2026-11-15", got.DueDate.String())
	require.Len(t, got.Lines, 1)
	assert.Equal(t, int64(2500), got.Lines[0].AmountMinor)
	assert.Equal(t, int64(2725), got.Totals.GrossMinor)
	assert.Equal(t, []geninvoices.RateTotal{{RateBasisPoints: 900, NetMinor: 2500, VatMinor: 225}}, got.Totals.ByRate)
}

func TestCreateInvoice_PassesTheDraft(t *testing.T) {
	s := &stubService{inv: invoices.Invoice{ID: "inv-2", Status: invoices.Draft, Currency: "EUR", Language: "en", Lines: []invoices.Line{}}}

	w := serve(s, http.MethodPost, "/api/v1/invoices", map[string]any{
		"customer_id": "cust-1", "reference": "PO-7", "payment_term_days": 7, "language": "nl", "issue_date": "2026-11-20",
		"lines": []map[string]any{{"description": "Coffee beans", "quantity_milli": 1500, "unit_price_minor": 1250, "vat_code_id": "vat-21"}},
	})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	in := s.gotInput
	assert.Equal(t, "cust-1", *in.CustomerID)
	assert.Equal(t, "PO-7", in.Reference)
	assert.Equal(t, 7, *in.PaymentTermDays)
	assert.Equal(t, "nl", in.Language)
	assert.Equal(t, time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), *in.IssueDate)
	require.Len(t, in.Lines, 1)
	assert.Equal(t, int64(1500), in.Lines[0].QuantityMilli)
	assert.Equal(t, "vat-21", *in.Lines[0].VATCodeID)
	assert.Nil(t, in.BillTo)
	got := decode(t, w)
	assert.Equal(t, []geninvoices.Line{}, got.Lines, "never null")
	assert.Nil(t, got.IssueDate)
}

func TestListInvoices_Filters(t *testing.T) {
	s := &stubService{inv: issued()}

	w := serve(s, http.MethodGet, "/api/v1/invoices?status=issued&q=jan&customer_id=cust-1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, invoices.Filter{Status: invoices.Issued, Query: "jan", CustomerID: "cust-1"}, s.filter)
}

func TestListInvoices_ByOrderIsZeroOrOne(t *testing.T) {
	s := &stubService{inv: issued()}
	w := serve(s, http.MethodGet, "/api/v1/invoices?sales_order_id=order-1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "order-1", s.gotID)
	assert.Contains(t, w.Body.String(), `"number":"2026-0001"`)

	none := &stubService{err: fmt.Errorf("findOrderInvoice: %w", invoices.ErrNotFound)}
	w = serve(none, http.MethodGet, "/api/v1/invoices?sales_order_id=order-2", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())
}

func TestActions_RouteToTheService(t *testing.T) {
	s := &stubService{inv: issued()}
	assert.Equal(t, http.StatusOK, serve(s, http.MethodPut, "/api/v1/invoices/inv-1", map[string]any{}).Code)
	assert.Equal(t, http.StatusOK, serve(s, http.MethodPost, "/api/v1/invoices/inv-1/issue", nil).Code)
	assert.Equal(t, http.StatusOK, serve(s, http.MethodDelete, "/api/v1/invoices/inv-1", nil).Code)
	assert.Equal(t, http.StatusCreated, serve(s, http.MethodPost, "/api/v1/invoices/from-order", map[string]any{"sales_order_id": "order-1"}).Code)
	assert.Equal(t, []string{"update", "issue", "delete", "fromOrder"}, s.calls)
}

func TestErrors_MapToStatusAndCode(t *testing.T) {
	cases := map[error]int{
		invoices.ErrNotFound:             http.StatusNotFound,
		invoices.ErrNotDraft:             http.StatusConflict,
		invoices.ErrOrderAlreadyInvoiced: http.StatusConflict,
		invoices.ErrNoLines:              http.StatusUnprocessableEntity,
		invoices.ErrUnknownVATCode:       http.StatusUnprocessableEntity,
		invoices.ErrBillToMissing:        http.StatusUnprocessableEntity,
	}
	for domainErr, status := range cases {
		t.Run(domainErr.Error(), func(t *testing.T) {
			w := serve(&stubService{err: fmt.Errorf("issueInvoice: %w", domainErr)}, http.MethodPost, "/api/v1/invoices/inv-1/issue", nil)

			require.Equal(t, status, w.Code, w.Body.String())
			code, _, _ := errs.CodeOf(domainErr)
			assert.Contains(t, w.Body.String(), code)
		})
	}

	w := serve(&stubService{err: fmt.Errorf("boom: secret dsn")}, http.MethodGet, "/api/v1/invoices/inv-1", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}
