package mbimport_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/mbimport"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (f *fake) CheckInvoiceTotals(_ context.Context, cursor string, limit int) (*appmb.TotalCheck, error) {
	f.gotCursor, f.gotLimit = cursor, limit
	return f.totals, f.err
}
func (f *fake) CorrectInvoiceTotals(_ context.Context, ids []string) (*appmb.TotalCheck, error) {
	f.gotIDs = ids
	return f.totals, f.err
}
func (f *fake) TypeInvoiceTotal(_ context.Context, id string, gross int64, perRate map[int]int64) (*appmb.TotalCase, error) {
	f.gotIDs, f.gotGross, f.gotRates = []string{id}, gross, perRate
	return f.typed, f.err
}

// coffeeCase is the made-up invoice 0.01 short: 5.44 here, 5.45 in
// Moneybird.
func coffeeCase() appmb.TotalCase {
	return appmb.TotalCase{InvoiceID: "inv-1", Number: "MB-0001", Currency: "EUR", Status: mbimport.TotalCorrect,
		Before: invoices.Totals{Gross: 544, Net: 499, VAT: 45}, Right: &invoices.Totals{Gross: 545, Net: 500, VAT: 45},
		Paid: 545, State: invoices.StateRefundDue, StateAfter: invoices.StatePaid, Rates: []int{900}}
}

func TestCheckInvoiceTotals(t *testing.T) {
	notFound := appmb.TotalCase{InvoiceID: "inv-2", Number: "MB-0002", Currency: "EUR", Status: mbimport.TotalNotFound,
		Before: invoices.Totals{Gross: 1000}, State: invoices.StateOpen, Rates: []int{2100}}
	f := &fake{totals: &appmb.TotalCheck{Connected: true, Checked: 100, Total: 250, NextCursor: "inv-9", Cases: []appmb.TotalCase{coffeeCase(), notFound}}}
	w := do(t, f, http.MethodGet, "/api/v1/moneybird-import/invoice-totals?cursor=inv-0&limit=100", "", middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-0", f.gotCursor)
	assert.Equal(t, 100, f.gotLimit)
	body := w.Body.String()
	assert.Contains(t, body, `"next_cursor":"inv-9"`)
	assert.Contains(t, body, `"difference_minor":1`)
	assert.Contains(t, body, `"net_difference_minor":1`)
	assert.Contains(t, body, `"right_gross_minor":545`)
	assert.Contains(t, body, `"right_gross_minor":null`, "not known without Moneybird")
	assert.Contains(t, body, `"state_after":"paid"`)
}

func TestApplyInvoiceTotals(t *testing.T) {
	done := coffeeCase()
	done.Applied, done.State = true, invoices.StatePaid
	f := &fake{totals: &appmb.TotalCheck{Connected: true, Checked: 1, Total: 1, Cases: []appmb.TotalCase{done}}}
	w := do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/apply", `{"invoice_ids":["inv-1"]}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"inv-1"}, f.gotIDs)
	assert.Contains(t, w.Body.String(), `"applied":true`)

	w = do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/apply", `{"invoice_ids":[]}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	w = do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/apply", `{"invoice_ids":`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestTypeInvoiceTotal(t *testing.T) {
	typed := coffeeCase()
	typed.Status, typed.Applied = mbimport.TotalNotConnected, true
	f := &fake{typed: &typed}
	w := do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/inv-1/typed-total",
		`{"gross_minor":1755,"rates":[{"vat_rate_basis_points":900,"gross_minor":545},{"vat_rate_basis_points":2100,"gross_minor":1210}]}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"inv-1"}, f.gotIDs)
	assert.Equal(t, int64(1755), f.gotGross)
	assert.Equal(t, map[int]int64{900: 545, 2100: 1210}, f.gotRates)

	w = do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/inv-1/typed-total", `{"gross_minor":545}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, f.gotRates, "one rate: the total alone")

	for err, status := range map[error]int{appmb.ErrInvoiceNotImported: http.StatusNotFound, mbimport.ErrTypedPerRate: http.StatusUnprocessableEntity,
		mbimport.ErrTypedNotRounding: http.StatusUnprocessableEntity, appmb.ErrTypedNotNeeded: http.StatusUnprocessableEntity,
		invoices.ErrImportPeriodFiled: http.StatusUnprocessableEntity, appmb.ErrTotalsCheckOff: http.StatusInternalServerError} {
		w = do(t, &fake{err: err}, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/inv-1/typed-total", `{"gross_minor":545}`, middleware.RoleCustomerOwner)
		assert.Equal(t, status, w.Code, err.Error())
	}
	w = do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/inv-1/typed-total", `{"gross_minor":"x"}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestInvoiceTotals_OwnersAndAdminsOnly(t *testing.T) {
	f := &fake{totals: &appmb.TotalCheck{}, typed: &appmb.TotalCase{}}
	for _, role := range []middleware.Role{middleware.RoleCustomerUser, middleware.RoleSuperAdmin} {
		w := do(t, f, http.MethodGet, "/api/v1/moneybird-import/invoice-totals", "", role)
		assert.Equal(t, http.StatusForbidden, w.Code, role)
		w = do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/apply", `{"invoice_ids":["inv-1"]}`, role)
		assert.Equal(t, http.StatusForbidden, w.Code, role)
		w = do(t, f, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/inv-1/typed-total", `{"gross_minor":545}`, role)
		assert.Equal(t, http.StatusForbidden, w.Code, role)
	}
	assert.Nil(t, f.gotIDs, "nothing asked")

	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(f))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/moneybird-import/invoice-totals", strings.NewReader("")))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestCheckInvoiceTotals_Errors(t *testing.T) {
	w := do(t, &fake{err: appmb.ErrTotalsCheckOff}, http.MethodGet, "/api/v1/moneybird-import/invoice-totals", "", middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	w = do(t, &fake{err: mbimport.ErrTokenRejected}, http.MethodPost, "/api/v1/moneybird-import/invoice-totals/apply", `{"invoice_ids":["a"]}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}
