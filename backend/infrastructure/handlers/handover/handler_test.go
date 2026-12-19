package handover_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genhandover "github.com/adirkuhn/commerceos/api/handover"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/handover"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

const (
	shipmentID = "3f2b8c1a-9d4e-4f6a-8b7c-1e2d3c4b5a69"
	orderID    = "7a6b5c4d-3e2f-4a1b-9c8d-0e1f2a3b4c5d"
	handoverID = "0b1c2d3e-4f5a-4b6c-8d7e-9f0a1b2c3d4e"
)

var pkg = shippingDomain.HandoverPackage{ShipmentID: shipmentID, SalesOrderID: orderID, OrderNumber: "1001", Barcode: "3SABC",
	Carrier: shippingDomain.CarrierPostNL, RecipientName: "Jane", PostalCode: "1012 LG", City: "Amsterdam",
	PackedAt: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC), Packed: true}

type stubs struct {
	err        error
	readyIn    appshipping.ListHandoverReadyInput
	scanned    [2]string
	confirmed  appshipping.ConfirmHandoverInput
	listedFrom time.Time
	listedFor  string
}

func (s *stubs) ready() *stubReady     { return &stubReady{s} }
func (s *stubs) scan() *stubScan       { return &stubScan{s} }
func (s *stubs) confirm() *stubConfirm { return &stubConfirm{s} }
func (s *stubs) list() *stubList       { return &stubList{s} }

type stubReady struct{ *stubs }

func (s *stubReady) Execute(_ context.Context, in appshipping.ListHandoverReadyInput) (*appshipping.ListHandoverReadyResult, error) {
	s.readyIn = in
	if s.err != nil {
		return nil, s.err
	}
	return &appshipping.ListHandoverReadyResult{Packages: []shippingDomain.HandoverPackage{pkg}, Total: 21, Page: 2, PerPage: 20}, nil
}

type stubScan struct{ *stubs }

func (s *stubScan) Execute(_ context.Context, handler, code string) (*shippingDomain.HandoverPackage, error) {
	s.scanned = [2]string{handler, code}
	if s.err != nil {
		return nil, s.err
	}
	p := pkg
	return &p, nil
}

type stubConfirm struct{ *stubs }

func (s *stubConfirm) Execute(_ context.Context, in appshipping.ConfirmHandoverInput) (*shippingDomain.Handover, error) {
	s.confirmed = in
	if s.err != nil {
		return nil, s.err
	}
	h, _ := shippingDomain.ParseHandoverHandler(in.Handler)
	return &shippingDomain.Handover{ID: handoverID, Handler: h, CreatedBy: in.UserID, CreatedAt: time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC),
		Items: []shippingDomain.HandoverItem{{ShipmentID: shipmentID, SalesOrderID: orderID, OrderNumber: "1001"}}}, nil
}

type stubList struct{ *stubs }

func (s *stubList) Execute(_ context.Context, since time.Time, handler string) ([]shippingDomain.Handover, error) {
	s.listedFrom, s.listedFor = since, handler
	return nil, s.err
}

func newRouter(t *testing.T, s *stubs) *gin.Engine {
	t.Helper()
	spec, err := genhandover.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte("s")))
	g.Use(middleware.RequireRole(handover.StaffRoles...))
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genhandover.RegisterHandlers(g, handover.NewHandler(handover.UseCases{Ready: s.ready(), Scan: s.scan(), Confirm: s.confirm(), List: s.list()}))
	return r
}

func do(t *testing.T, r *gin.Engine, method, path, body string, role middleware.Role) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "8d0c3f4e-1a2b-4c5d-9e8f-7a6b5c4d3e2f", Role: role,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte("s"))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return body.Error.Code
}

func TestListReady(t *testing.T) {
	s := &stubs{}
	w := do(t, newRouter(t, s), http.MethodGet, "/api/v1/handovers/ready?handler=carrier:postnl&q=1012&page=2&per_page=20", "", middleware.RoleCustomerUser)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appshipping.ListHandoverReadyInput{Handler: "carrier:postnl", Search: "1012", Page: 2, PerPage: 20}, s.readyIn)
	var got genhandover.HandoverPackageListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, int64(21), got.Meta.Total)
	require.Len(t, got.Data, 1)
	assert.Equal(t, "3SABC", got.Data[0].Barcode)
	assert.Equal(t, 1, got.Data[0].Carrier)
	assert.Nil(t, got.Data[0].CourierId)
}

func TestScan(t *testing.T) {
	s := &stubs{}
	w := do(t, newRouter(t, s), http.MethodPost, "/api/v1/handovers/scan", `{"handler":"carrier:postnl","code":"3SABC"}`, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"carrier:postnl", "3SABC"}, s.scanned)
}

func TestConfirm(t *testing.T) {
	s := &stubs{}
	w := do(t, newRouter(t, s), http.MethodPost, "/api/v1/handovers", `{"handler":"carrier:postnl","shipment_ids":["`+shipmentID+`"]}`, middleware.RoleCustomerUser)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, appshipping.ConfirmHandoverInput{Handler: "carrier:postnl", ShipmentIDs: []string{shipmentID}, UserID: "00000000-0000-4000-8000-000000000001"}, s.confirmed)
	var got genhandover.HandoverResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "carrier:postnl", got.Data.Handler)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", got.Data.CreatedBy)
	require.Len(t, got.Data.Items, 1)
}

func TestListHandovers(t *testing.T) {
	s := &stubs{}
	w := do(t, newRouter(t, s), http.MethodGet, "/api/v1/handovers?since=2026-12-12T00:00:00Z&handler=carrier:dpd", "", middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), s.listedFrom.UTC())
	assert.Equal(t, "carrier:dpd", s.listedFor)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())
}

func TestErrors(t *testing.T) {
	scanBody := `{"handler":"carrier:postnl","code":"3SABC"}`
	for name, tc := range map[string]struct {
		method, path, body string
		role               middleware.Role
		err                error
		status             int
		code               string
	}{
		"no token":       {http.MethodPost, "/api/v1/handovers/scan", scanBody, "", nil, http.StatusUnauthorized, ""},
		"unknown role":   {http.MethodPost, "/api/v1/handovers/scan", scanBody, "pos_terminal", nil, http.StatusForbidden, "FORBIDDEN"},
		"not found":      {http.MethodPost, "/api/v1/handovers/scan", scanBody, middleware.RoleCustomerUser, shippingDomain.ErrHandoverPackageNotFound, http.StatusNotFound, "HANDOVER_PACKAGE_NOT_FOUND"},
		"wrong carrier":  {http.MethodPost, "/api/v1/handovers/scan", scanBody, middleware.RoleCustomerUser, shippingDomain.ErrHandoverWrongCarrier, http.StatusUnprocessableEntity, "HANDOVER_WRONG_CARRIER"},
		"handed over":    {http.MethodPost, "/api/v1/handovers/scan", scanBody, middleware.RoleCustomerUser, shippingDomain.ErrHandoverAlreadyHandedOver, http.StatusConflict, "HANDOVER_ALREADY_HANDED_OVER"},
		"bad handler":    {http.MethodGet, "/api/v1/handovers/ready?handler=x", "", middleware.RoleCustomerUser, shippingDomain.ErrHandoverHandlerInvalid, http.StatusUnprocessableEntity, "HANDOVER_HANDLER_INVALID"},
		"empty handover": {http.MethodPost, "/api/v1/handovers", `{"handler":"carrier:postnl","shipment_ids":[]}`, middleware.RoleCustomerUser, nil, http.StatusBadRequest, ""},
		"not a uuid":     {http.MethodPost, "/api/v1/handovers", `{"handler":"carrier:postnl","shipment_ids":["nope"]}`, middleware.RoleCustomerUser, nil, http.StatusBadRequest, ""},
		"missing since":  {http.MethodGet, "/api/v1/handovers", "", middleware.RoleCustomerUser, nil, http.StatusBadRequest, ""},
		"confirm stale":  {http.MethodPost, "/api/v1/handovers", `{"handler":"carrier:postnl","shipment_ids":["` + shipmentID + `"]}`, middleware.RoleCustomerUser, shippingDomain.ErrHandoverPackageNotFound, http.StatusNotFound, "HANDOVER_PACKAGE_NOT_FOUND"},
		"internal":       {http.MethodGet, "/api/v1/handovers?since=2026-12-12T00:00:00Z", "", middleware.RoleCustomerUser, assert.AnError, http.StatusInternalServerError, "INTERNAL"},
	} {
		t.Run(name, func(t *testing.T) {
			w := do(t, newRouter(t, &stubs{err: tc.err}), tc.method, tc.path, tc.body, tc.role)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.code != "" {
				assert.Equal(t, tc.code, errorCode(t, w))
			}
		})
	}
}
