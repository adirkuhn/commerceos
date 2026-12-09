package invoices_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// stubRecurringService is stubService with recurring invoices.
type stubRecurringService struct {
	*stubService
	gotRec    invoices.RecurringInput
	gotActive *bool
	rec       invoices.Recurring
	recErr    error
}

func (s *stubRecurringService) CreateRecurring(_ context.Context, in invoices.RecurringInput) (*invoices.Recurring, error) {
	s.gotRec = in
	return &s.rec, s.recErr
}
func (s *stubRecurringService) UpdateRecurring(_ context.Context, _ string, in invoices.RecurringInput) (*invoices.Recurring, error) {
	s.gotRec = in
	return &s.rec, s.recErr
}
func (s *stubRecurringService) GetRecurring(context.Context, string) (*invoices.Recurring, error) {
	return &s.rec, s.recErr
}
func (s *stubRecurringService) ListRecurring(context.Context) ([]invoices.Recurring, error) {
	return []invoices.Recurring{s.rec}, s.recErr
}
func (s *stubRecurringService) DeleteRecurring(context.Context, string) error { return s.recErr }
func (s *stubRecurringService) SetRecurringActive(_ context.Context, _ string, active bool) (*invoices.Recurring, error) {
	s.gotActive = &active
	return &s.rec, s.recErr
}

func sampleRecurring() invoices.Recurring {
	vat := "v21"
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return invoices.Recurring{ID: "rec-1", CustomerID: "cust-1", CustomerName: "Example Shop B.V.", Currency: "EUR", Every: 1, Unit: invoices.Month,
		StartDate: start, NextDate: start, Active: true, AutoSend: true,
		Lines: []invoices.RecurringLine{{Description: "Hosting", QuantityMilli: 1000, UnitPriceMinor: 2500, VATCodeID: &vat}}}
}

func serveRecurring(s *stubRecurringService, method, path string, body any) (int, []byte) {
	w := serveWith(s, method, path, body)
	return w.Code, w.Body.Bytes()
}

func TestCreateRecurringInvoice(t *testing.T) {
	s := &stubRecurringService{stubService: &stubService{}, rec: sampleRecurring()}

	code, body := serveRecurring(s, http.MethodPost, "/api/v1/recurring-invoices", map[string]any{
		"customer_id": "cust-1", "every": 3, "unit": "month", "start_date": "2026-12-01", "end_date": "2027-12-01", "auto_send": true,
		"lines": []map[string]any{{"description": "Hosting", "quantity_milli": 1000, "unit_price_minor": 2500, "vat_code_id": "v21"}},
	})

	require.Equal(t, http.StatusCreated, code, string(body))
	assert.Equal(t, 3, s.gotRec.Every)
	assert.Equal(t, invoices.Month, s.gotRec.Unit)
	assert.True(t, s.gotRec.AutoSend)
	assert.Equal(t, "2027-12-01", s.gotRec.EndDate.Format("2006-01-02"))
	assert.Equal(t, "v21", *s.gotRec.Lines[0].VATCodeID)
	var resp geninvoices.RecurringInvoiceResponse
	require.NoError(t, json.Unmarshal(body, &resp))
	assert.Equal(t, "Example Shop B.V.", resp.Data.CustomerName)
	assert.Equal(t, "2026-12-01", resp.Data.NextDate.String())
	assert.False(t, resp.Data.Ended)
}

func TestRecurringInvoice_refused(t *testing.T) {
	s := &stubRecurringService{stubService: &stubService{}, recErr: invoices.ErrRecurringStartsToday}
	code, _ := serveRecurring(s, http.MethodPut, "/api/v1/recurring-invoices/rec-1", map[string]any{
		"customer_id": "cust-1", "every": 1, "unit": "month", "start_date": "2026-11-28",
		"lines": []map[string]any{{"description": "Hosting", "quantity_milli": 1000, "unit_price_minor": 2500, "vat_code_id": "v21"}},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, code)

	s.recErr = invoices.ErrRecurringNotFound
	code, _ = serveRecurring(s, http.MethodGet, "/api/v1/recurring-invoices/rec-9", nil)
	assert.Equal(t, http.StatusNotFound, code)
}

func TestPauseRecurringInvoice(t *testing.T) {
	s := &stubRecurringService{stubService: &stubService{}, rec: sampleRecurring()}

	code, _ := serveRecurring(s, http.MethodPut, "/api/v1/recurring-invoices/rec-1/active", map[string]any{"active": false})

	require.Equal(t, http.StatusOK, code)
	require.NotNil(t, s.gotActive)
	assert.False(t, *s.gotActive)
}

func TestListInvoices_madeByARecurringInvoice(t *testing.T) {
	s := &stubService{}
	serve(s, http.MethodGet, "/api/v1/invoices?recurring_invoice_id=rec-1", nil)

	assert.Equal(t, "rec-1", s.filter.RecurringID)
}
