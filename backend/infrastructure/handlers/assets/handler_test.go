package assets_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genassets "github.com/adirkuhn/commerceos/api/assets"
	appassets "github.com/adirkuhn/commerceos/application/assets"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/ledger"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/assets"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const (
	secret  = "test-secret"
	assetID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a21"
	accCost = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a31"
	accDep  = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a32"
	accExp  = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a33"
	accBank = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a34"
)

func van() assets.Asset {
	return assets.Asset{ID: assetID, Name: "Delivery van", AssetAccountID: accCost, DepreciationAccountID: accDep, ExpenseAccountID: accExp,
		PurchaseDate: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), Cost: 1000000, Residual: 100000, LifeMonths: 36,
		StartMonth: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), CreatedAt: time.Date(2026, 3, 16, 8, 0, 0, 0, time.UTC)}
}

type fake struct {
	asset   assets.Asset
	created *appassets.Input
	dispose *appassets.DisposeInput
	picks   map[ledger.Role]string
	filter  assets.Filter
	err     error
}

func (f *fake) Accounts(context.Context) (appassets.Accounts, error) {
	return appassets.Accounts{Ledger: true, Roles: map[ledger.Role]appassets.Account{ledger.RoleFixedAssets: {ID: accCost, Code: "0200", Name: "Fixed assets"}}}, f.err
}
func (f *fake) SetUpAccounts(_ context.Context, picks map[ledger.Role]string) (appassets.Accounts, error) {
	f.picks = picks
	return f.Accounts(context.Background())
}
func (f *fake) List(_ context.Context, filter assets.Filter) ([]appassets.Row, error) {
	f.filter = filter
	return []appassets.Row{{Asset: f.asset, Accumulated: 225000, BookValue: 775000}}, f.err
}
func (f *fake) Get(context.Context, string) (*appassets.Detail, error) {
	if f.err != nil {
		return nil, f.err
	}
	d := &appassets.Detail{Row: appassets.Row{Asset: f.asset, Accumulated: 25000, BookValue: 975000}}
	for i, m := range f.asset.Schedule()[:2] {
		sm := appassets.ScheduleMonth{Month: m, Written: i == 0, After: int64(i+1) * m.Amount}
		if i == 0 {
			sm.EntryID = "entry-1"
		}
		d.Schedule = append(d.Schedule, sm)
	}
	return d, nil
}
func (f *fake) Create(_ context.Context, in appassets.Input) (*assets.Asset, error) {
	f.created = &in
	return &f.asset, f.err
}
func (f *fake) Update(_ context.Context, _ string, in appassets.Input) (*assets.Asset, error) {
	f.created = &in
	return &f.asset, f.err
}
func (f *fake) Delete(context.Context, string) error { return f.err }
func (f *fake) Dispose(_ context.Context, _ string, in appassets.DisposeInput) (*assets.Asset, error) {
	f.dispose = &in
	if f.err == nil {
		_ = f.asset.Dispose(in.On, in.Proceeds, in.ProceedsAccountID, time.Now())
	}
	return &f.asset, f.err
}
func (f *fake) UndoDisposal(context.Context, string) (*assets.Asset, error) { return &f.asset, f.err }

func do(t *testing.T, f *fake, method, path, body string, role middleware.Role) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(f))
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	contract(t, method, path, body, w)
	return w
}

func contract(t *testing.T, method, path, body string, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := genassets.GetSpec()
	require.NoError(t, err)
	spec.Servers = nil
	rt, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	probe := httptest.NewRequest(method, path[len("/api/v1"):], strings.NewReader(body))
	probe.Header.Set("Content-Type", "application/json")
	route, params, err := rt.FindRoute(probe)
	if errors.Is(err, routers.ErrPathNotFound) {
		t.Fatalf("no contract for %s", path)
	}
	require.NoError(t, err)
	in := &openapi3filter.RequestValidationInput{Request: probe, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
	if w.Code < 400 {
		require.NoError(t, openapi3filter.ValidateRequest(context.Background(), in), "request breaks the contract")
	}
	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
		Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())), Options: &openapi3filter.Options{IncludeResponseStatus: true}}
	require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response breaks the contract: %d %s", w.Code, w.Body.String())
}

func TestList_FiltersAndValues(t *testing.T) {
	f := &fake{asset: van()}
	w := do(t, f, http.MethodGet, "/api/v1/fixed-assets?status=disposed", "", middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, f.filter.Disposed)
	assert.True(t, *f.filter.Disposed)
	var resp genassets.FixedAssetListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data, 1)
	assert.Equal(t, int64(25000), resp.Data[0].MonthlyMinor)
	assert.Equal(t, int64(775000), resp.Data[0].BookValueMinor)
}

func TestCreate_FromAPurchaseLine(t *testing.T) {
	f := &fake{asset: van()}
	body := `{"name":"Delivery van","description":null,"asset_account_id":null,"depreciation_account_id":null,"expense_account_id":null,
		"purchase_date":"2026-03-15","cost_minor":1000000,"residual_minor":100000,"life_months":36,
		"start_month":"2026-04-01","purchase_line":{"document_id":"` + assetID + `","position":2}}`
	w := do(t, f, http.MethodPost, "/api/v1/fixed-assets", body, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.NotNil(t, f.created)
	assert.Equal(t, &assets.FromLine{DocumentID: assetID, Position: 2}, f.created.From)
	assert.Equal(t, "", f.created.AssetAccountID, "left to the role account")
	var resp genassets.FixedAssetResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data.Schedule, 2)
	assert.Equal(t, "entry-1", *resp.Data.Schedule[0].EntryId)
	assert.Nil(t, resp.Data.Schedule[1].EntryId)
}

func TestWrites_OwnersAndAdminsOnly(t *testing.T) {
	w := do(t, &fake{asset: van()}, http.MethodDelete, "/api/v1/fixed-assets/"+assetID, "", middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestDispose_AndItsRefusals(t *testing.T) {
	f := &fake{asset: van()}
	w := do(t, f, http.MethodPost, "/api/v1/fixed-assets/"+assetID+"/dispose",
		`{"disposed_on":"2026-10-15","proceeds_minor":900000,"proceeds_account_id":"`+accBank+`"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, int64(900000), f.dispose.Proceeds)
	var resp genassets.FixedAssetResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, int64(50000), *resp.Data.ResultMinor)

	f = &fake{asset: van(), err: assets.ErrDisposed}
	w = do(t, f, http.MethodPost, "/api/v1/fixed-assets/"+assetID+"/restore", "", middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusConflict, w.Code)
	f.err = assets.ErrCostNotPositive
	w = do(t, f, http.MethodPut, "/api/v1/fixed-assets/"+assetID,
		`{"name":"x","purchase_date":"2026-03-15","cost_minor":1,"life_months":1}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "ASSET_COST_NOT_POSITIVE")
	f.err = assets.ErrNotFound
	w = do(t, f, http.MethodGet, "/api/v1/fixed-assets/"+assetID, "", middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestAccounts(t *testing.T) {
	f := &fake{asset: van()}
	w := do(t, f, http.MethodPut, "/api/v1/fixed-asset-accounts", `{"fixed_assets":null,"accumulated_depreciation":null,"depreciation":null,"disposal_result":"`+accExp+`"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, map[ledger.Role]string{ledger.RoleDisposalResult: accExp}, f.picks)
	var resp genassets.FixedAssetAccountsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.False(t, resp.Data.Complete)
	require.Len(t, resp.Data.Accounts, 4)
	assert.Equal(t, "0200", *resp.Data.Accounts[0].Code)
	assert.Nil(t, resp.Data.Accounts[3].AccountId)
}
