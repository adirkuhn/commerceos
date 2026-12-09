package fx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genfx "github.com/adirkuhn/commerceos/api/fx"
	appfx "github.com/adirkuhn/commerceos/application/fx"
	fxDomain "github.com/adirkuhn/commerceos/domain/fx"
	fxhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/fx"
)

func init() { gin.SetMode(gin.TestMode) }

var day = time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

type stubService struct {
	setCurrency string
	setDate     time.Time
	setMicros   int64
	err         error
	ecb         *bool
}

func usd(micros int64) *fxDomain.ExchangeRate {
	return &fxDomain.ExchangeRate{RateDate: day, BaseCurrency: "EUR", CurrencyCode: "USD", RateMicros: micros, Source: fxDomain.SourceManual, UpdatedAt: day}
}

func (s *stubService) Current(context.Context) (*appfx.CurrentView, error) {
	return &appfx.CurrentView{BaseCurrency: "EUR", Date: day, Rates: []fxDomain.ExchangeRate{*usd(1_087_600)}}, s.err
}
func (s *stubService) History(context.Context, string, *time.Time, *time.Time) ([]fxDomain.ExchangeRate, error) {
	return []fxDomain.ExchangeRate{*usd(1_087_600)}, s.err
}
func (s *stubService) RateOn(_ context.Context, c string, d time.Time) (*fxDomain.ExchangeRate, error) {
	if s.err != nil {
		return nil, s.err
	}
	return usd(1_087_600), nil
}
func (s *stubService) SetManual(_ context.Context, c string, d time.Time, m int64) (*fxDomain.ExchangeRate, error) {
	s.setCurrency, s.setDate, s.setMicros = c, d, m
	if s.err != nil {
		return nil, s.err
	}
	return usd(m), nil
}
func (s *stubService) DeleteManual(context.Context, string, time.Time) error { return s.err }
func (s *stubService) Settings(context.Context) (*appfx.SettingsView, error) {
	return &appfx.SettingsView{BaseCurrency: "EUR"}, s.err
}
func (s *stubService) UpdateSettings(_ context.Context, on bool) (*appfx.SettingsView, error) {
	s.ecb = &on
	if s.err != nil {
		return nil, s.err
	}
	return &appfx.SettingsView{ECBEnabled: on, BaseCurrency: "EUR", LastECBDate: &day}, nil
}
func (s *stubService) FetchECBNow(context.Context) (*appfx.FetchResult, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &appfx.FetchResult{Days: 2, Rates: 60, ToDate: &day}, nil
}

func router(t *testing.T, svc *stubService) *gin.Engine {
	t.Helper()
	spec, err := genfx.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genfx.RegisterHandlers(g, fxhandler.NewHandler(svc))
	return r
}

func do(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSetExchangeRate(t *testing.T) {
	svc := &stubService{}
	w := do(router(t, svc), http.MethodPut, "/api/v1/fx/rates/USD/2026-12-04", `{"rate_micros":1087600}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "USD", svc.setCurrency)
	assert.Equal(t, day, svc.setDate)
	assert.Equal(t, int64(1_087_600), svc.setMicros)
	var body struct{ Data genfx.ExchangeRate }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "2026-12-04", body.Data.RateDate.String())
	assert.Equal(t, genfx.Manual, body.Data.Source)
}

func TestSetExchangeRate_needs_the_rate(t *testing.T) {
	w := do(router(t, &stubService{}), http.MethodPut, "/api/v1/fx/rates/USD/2026-12-04", `{}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSetExchangeRate_maps_domain_errors(t *testing.T) {
	w := do(router(t, &stubService{err: fxDomain.ErrBaseCurrency}), http.MethodPut, "/api/v1/fx/rates/EUR/2026-12-04", `{"rate_micros":1000000}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "EXCHANGE_RATE_BASE_CURRENCY")
}

func TestRateOn_not_found(t *testing.T) {
	w := do(router(t, &stubService{err: fxDomain.ErrExchangeRateNotFound}), http.MethodGet, "/api/v1/fx/rate-on?currency_code=USD&date=2026-12-04", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "EXCHANGE_RATE_NOT_FOUND")
}

func TestCurrent(t *testing.T) {
	w := do(router(t, &stubService{}), http.MethodGet, "/api/v1/fx/rates/current", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"base_currency":"EUR"`)
	assert.Contains(t, w.Body.String(), `"rate_micros":1087600`)
}

func TestSettings(t *testing.T) {
	svc := &stubService{}
	w := do(router(t, svc), http.MethodPut, "/api/v1/fx/settings", `{"ecb_enabled":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, *svc.ecb)
	assert.Contains(t, w.Body.String(), `"last_ecb_date":"2026-12-04"`)

	w = do(router(t, svc), http.MethodGet, "/api/v1/fx/settings", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"last_ecb_date":null`)

	w = do(router(t, &stubService{err: fxDomain.ErrForbidden}), http.MethodPut, "/api/v1/fx/settings", `{"ecb_enabled":true}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestFetchECB(t *testing.T) {
	w := do(router(t, &stubService{}), http.MethodPost, "/api/v1/fx/ecb-fetch", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"rates":60`)

	w = do(router(t, &stubService{err: fxDomain.ErrECBOff}), http.MethodPost, "/api/v1/fx/ecb-fetch", "")
	assert.Equal(t, http.StatusConflict, w.Code)
	w = do(router(t, &stubService{err: fxDomain.ErrECBUnavailable}), http.MethodPost, "/api/v1/fx/ecb-fetch", "")
	assert.Equal(t, http.StatusBadGateway, w.Code)
}

func TestDelete_not_found(t *testing.T) {
	w := do(router(t, &stubService{err: fxDomain.ErrExchangeRateNotFound}), http.MethodDelete, "/api/v1/fx/rates/USD/2026-12-04", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}
