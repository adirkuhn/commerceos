package invoices_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// reopenStub is the invoice service that also reopens issued invoices.
type reopenStub struct {
	stubService
	refusal  error
	reopened string
}

func (s *reopenStub) CheckReopen(_ context.Context, id string) error {
	s.gotID = id
	return s.refusal
}

func (s *reopenStub) Reopen(_ context.Context, id string) (*invoices.Invoice, error) {
	if s.refusal != nil {
		return nil, s.refusal
	}
	s.reopened = id
	inv := s.inv
	return &inv, nil
}

func TestReopenInvoice_ReturnsTheDraftKeepingItsNumber(t *testing.T) {
	s := &reopenStub{stubService: stubService{inv: invoices.Invoice{ID: "inv-1", Number: "2026-0007", Status: invoices.Draft, Currency: "EUR",
		Language: "en", Lines: []invoices.Line{}}}}

	w := serveAs(s, middleware.RoleCustomerOwner, http.MethodPost, "/api/v1/invoices/inv-1/reopen", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", s.reopened)
	var body geninvoices.InvoiceResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "2026-0007", body.Data.Number)
	assert.Equal(t, geninvoices.InvoiceStatus("draft"), body.Data.Status)
}

func TestReopenInvoice_RefusalsAre409WithTheirCode(t *testing.T) {
	for _, err := range []error{invoices.ErrReopenExternal, invoices.ErrReopenOrder, invoices.ErrReopenSent, invoices.ErrReopenPaid,
		invoices.ErrReopenCredited, invoices.ErrReopenPeriodLocked, invoices.ErrNotIssued} {
		s := &reopenStub{refusal: err}

		w := serveAs(s, middleware.RoleCustomerOwner, http.MethodPost, "/api/v1/invoices/inv-1/reopen", nil)

		assert.Equal(t, http.StatusConflict, w.Code, err.Error())
		var body struct{ Error struct{ Code string } }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.NotEqual(t, "CONFLICT", body.Error.Code, "its own code")
	}
}

func TestReopenInvoice_UnknownIs404(t *testing.T) {
	w := serveAs(&reopenStub{refusal: invoices.ErrNotFound}, middleware.RoleCustomerOwner, http.MethodPost, "/api/v1/invoices/x/reopen", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = serveAs(&reopenStub{refusal: invoices.ErrNotFound}, middleware.RoleCustomerOwner, http.MethodGet, "/api/v1/invoices/x/reopen", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestGetInvoiceReopen(t *testing.T) {
	w := serveAs(&reopenStub{}, middleware.RoleCustomerUser, http.MethodGet, "/api/v1/invoices/inv-1/reopen", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body geninvoices.ReopenCheckResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.True(t, body.Data.Allowed)
	assert.Nil(t, body.Data.Code)

	w = serveAs(&reopenStub{refusal: invoices.ErrReopenSent}, middleware.RoleCustomerUser, http.MethodGet, "/api/v1/invoices/inv-1/reopen", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.False(t, body.Data.Allowed)
	require.NotNil(t, body.Data.Code)
	assert.Equal(t, "INVOICE_REOPEN_SENT", *body.Data.Code)
	assert.Contains(t, *body.Data.Message, "credit note")
}

func TestDraftKeepingItsNumber_CannotBeDeleted(t *testing.T) {
	s := &stubService{err: invoices.ErrNumberKept}
	w := serveAs(s, middleware.RoleCustomerOwner, http.MethodDelete, "/api/v1/invoices/inv-1", nil)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "INVOICE_NUMBER_KEPT")
}
