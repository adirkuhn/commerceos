package invoices_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// repairStub is the invoice service that also repairs order totals.
type repairStub struct {
	stubService
	applied []string
	dry     bool
}

func (s *repairStub) report() *appinvoices.RepairReport {
	return &appinvoices.RepairReport{Checked: 12, Cases: []appinvoices.RepairCase{{
		InvoiceID: "inv-1", InvoiceNumber: "2026-0042", SalesOrderID: "order-1", OrderNumber: "1001", Currency: "EUR",
		OrderTotal: 7724, InvoiceTotal: 7725, Paid: 7724, Sent: true, Action: invoices.RepairReissue,
	}, {InvoiceID: "inv-2", OrderTotal: 100, InvoiceTotal: 163, Skip: invoices.SkipEditedByHand}}}
}

func (s *repairStub) OrderTotalRepair(context.Context) (*appinvoices.RepairReport, error) {
	s.dry = true
	return s.report(), s.err
}

func (s *repairStub) RepairOrderTotals(_ context.Context, ids []string) (*appinvoices.RepairReport, error) {
	s.applied = ids
	r := s.report()
	r.Cases[0].Applied, r.Cases[0].TotalAfter, r.Cases[0].CreditNoteNumber, r.Cases[0].NewInvoiceNumber = true, 7724, "2026-0050", "2026-0051"
	return r, s.err
}

func serveAs(s invoicehandler.Service, role middleware.Role, method, path string, body any) *httptest.ResponseRecorder {
	r := gin.New()
	g := r.Group("/api/v1", func(c *gin.Context) {
		c.Set("jwt_claims", &middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: role})
	})
	geninvoices.RegisterHandlers(g, invoicehandler.NewHandler(s, docs))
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

func TestGetOrderTotalRepair(t *testing.T) {
	s := &repairStub{}

	w := serveAs(s, middleware.RoleCustomerOwner, http.MethodGet, "/api/v1/invoices/order-total-repair", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, s.dry)
	assert.Nil(t, s.applied, "a dry run applies nothing")
	var body geninvoices.OrderTotalRepairResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, 12, body.Data.Checked)
	require.Len(t, body.Data.Cases, 2)
	c := body.Data.Cases[0]
	assert.Equal(t, "2026-0042", c.InvoiceNumber)
	assert.Equal(t, int64(1), c.DifferenceMinor)
	assert.Equal(t, geninvoices.OrderTotalRepairCaseAction("credit_and_reissue"), c.Action)
	assert.True(t, c.Sent)
	assert.False(t, c.Applied)
	assert.Equal(t, geninvoices.OrderTotalRepairCaseSkipReason("edited_by_hand"), body.Data.Cases[1].SkipReason)
}

func TestApplyOrderTotalRepair(t *testing.T) {
	s := &repairStub{}

	w := serveAs(s, middleware.RoleCustomerAdmin, http.MethodPost, "/api/v1/invoices/order-total-repair", map[string]any{"invoice_ids": []string{"inv-1"}})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"inv-1"}, s.applied)
	var body geninvoices.OrderTotalRepairResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	c := body.Data.Cases[0]
	assert.True(t, c.Applied)
	assert.Equal(t, int64(7724), c.TotalAfterMinor)
	assert.Equal(t, "2026-0051", c.NewInvoiceNumber)
}

func TestOrderTotalRepair_OwnerAndAdminOnly(t *testing.T) {
	for _, role := range []middleware.Role{middleware.RoleCustomerUser, middleware.RoleSuperAdmin} {
		s := &repairStub{}
		w := serveAs(s, role, http.MethodPost, "/api/v1/invoices/order-total-repair", map[string]any{})
		assert.Equal(t, http.StatusForbidden, w.Code, role)
		assert.Nil(t, s.applied)
		w = serveAs(s, role, http.MethodGet, "/api/v1/invoices/order-total-repair", nil)
		assert.Equal(t, http.StatusForbidden, w.Code, role)
		assert.False(t, s.dry)
	}
}
