// Package fx wires the Exchange Rates API (see api/fx's doc comment) to
// application/fx.
package fx

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genfx "github.com/adirkuhn/commerceos/api/fx"
	appfx "github.com/adirkuhn/commerceos/application/fx"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	fxDomain "github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/infrastructure/ecb"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	Current(ctx context.Context) (*appfx.CurrentView, error)
	History(ctx context.Context, currency string, from, to *time.Time) ([]fxDomain.ExchangeRate, error)
	RateOn(ctx context.Context, currency string, date time.Time) (*fxDomain.ExchangeRate, error)
	SetManual(ctx context.Context, currency string, date time.Time, rateMicros int64) (*fxDomain.ExchangeRate, error)
	DeleteManual(ctx context.Context, currency string, date time.Time) error
	Settings(ctx context.Context) (*appfx.SettingsView, error)
	UpdateSettings(ctx context.Context, ecbEnabled bool) (*appfx.SettingsView, error)
	FetchECBNow(ctx context.Context) (*appfx.FetchResult, error)
}

type Handler struct{ svc service }

func NewHandler(svc service) *Handler { return &Handler{svc: svc} }

var _ genfx.ServerInterface = (*Handler)(nil)

// NewService is the exchange-rate service on the real repositories and ECB.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appfx.Service {
	return appfx.NewService(appfx.Deps{
		DB: db, Rates: repositories.NewExchangeRateRepo(db), Settings: repositories.NewFXSettingsRepo(),
		Shop: repositories.NewTenantSettingsRepo(db), Feed: ecb.New(), Outbox: outbox,
	})
}

func Register(rg *gin.RouterGroup, db *gorm.DB) {
	genfx.RegisterHandlers(rg, NewHandler(NewService(db, repositories.NewOutboxRepository(db))))
}

func (h *Handler) ListExchangeRates(c *gin.Context, params genfx.ListExchangeRatesParams) {
	currency := ""
	if params.CurrencyCode != nil {
		currency = *params.CurrencyCode
	}
	rates, err := h.svc.History(c.Request.Context(), currency, datePtr(params.From), datePtr(params.To))
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, toGenRates(rates))
}

func (h *Handler) ListCurrentExchangeRates(c *gin.Context) {
	v, err := h.svc.Current(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, genfx.CurrentExchangeRates{
		BaseCurrency: v.BaseCurrency, Date: openapi_types.Date{Time: v.Date}, Rates: toGenRates(v.Rates),
	})
}

func (h *Handler) SetExchangeRate(c *gin.Context, currencyCode string, date openapi_types.Date) {
	var req genfx.SetExchangeRateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	r, err := h.svc.SetManual(c.Request.Context(), currencyCode, date.Time, req.RateMicros)
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, toGenRate(*r))
}

func (h *Handler) DeleteExchangeRate(c *gin.Context, currencyCode string, date openapi_types.Date) {
	if mapError(c, h.svc.DeleteManual(c.Request.Context(), currencyCode, date.Time)) != nil {
		return
	}
	middleware.OK(c, nil)
}

func (h *Handler) GetExchangeRateOn(c *gin.Context, params genfx.GetExchangeRateOnParams) {
	r, err := h.svc.RateOn(c.Request.Context(), params.CurrencyCode, params.Date.Time)
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, toGenRate(*r))
}

func (h *Handler) GetExchangeRateSettings(c *gin.Context) {
	v, err := h.svc.Settings(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, toGenSettings(v))
}

func (h *Handler) UpdateExchangeRateSettings(c *gin.Context) {
	var req genfx.ExchangeRateSettingsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	v, err := h.svc.UpdateSettings(c.Request.Context(), req.EcbEnabled)
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, toGenSettings(v))
}

func (h *Handler) FetchEcbRates(c *gin.Context) {
	res, err := h.svc.FetchECBNow(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, genfx.EcbFetch{Days: res.Days, Rates: res.Rates, ToDate: genDatePtr(res.ToDate)})
}

func datePtr(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func genDatePtr(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func toGenRates(rs []fxDomain.ExchangeRate) []genfx.ExchangeRate {
	out := make([]genfx.ExchangeRate, len(rs))
	for i, r := range rs {
		out[i] = toGenRate(r)
	}
	return out
}

func toGenRate(r fxDomain.ExchangeRate) genfx.ExchangeRate {
	return genfx.ExchangeRate{
		CurrencyCode: r.CurrencyCode, BaseCurrency: r.BaseCurrency, RateDate: openapi_types.Date{Time: r.RateDate},
		RateMicros: r.RateMicros, Source: genfx.ExchangeRateSource(r.Source), UpdatedAt: r.UpdatedAt,
	}
}

func toGenSettings(v *appfx.SettingsView) genfx.ExchangeRateSettings {
	return genfx.ExchangeRateSettings{EcbEnabled: v.ECBEnabled, BaseCurrency: v.BaseCurrency, LastEcbDate: genDatePtr(v.LastECBDate)}
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, fxDomain.ErrInvalidCurrencyCode), errors.Is(err, fxDomain.ErrInvalidRate),
		errors.Is(err, fxDomain.ErrInvalidDate), errors.Is(err, fxDomain.ErrBaseCurrency):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, fxDomain.ErrExchangeRateNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, fxDomain.ErrForbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.Is(err, fxDomain.ErrECBOff):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, fxDomain.ErrECBUnavailable), errors.Is(err, fxDomain.ErrECBInvalidFeed), errors.Is(err, fxDomain.ErrBaseNotPublished):
		middleware.FailErr(c, http.StatusBadGateway, "ECB_UNAVAILABLE", err)
	default:
		log.Printf("fx: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
