// Package lookups serves the company lookups API (api/lookups): VIES VAT
// number checks and KVK register searches.
package lookups

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genlookups "github.com/adirkuhn/commerceos/api/lookups"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	applookups "github.com/adirkuhn/commerceos/application/lookups"
	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/infrastructure/kvk"
	"github.com/adirkuhn/commerceos/infrastructure/kvkweb"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/vies"
)

type service interface {
	Availability(ctx context.Context) (applookups.Availability, error)
	Settings(ctx context.Context) (*applookups.SettingsView, error)
	UpdateSettings(ctx context.Context, vies, kvk bool, env lookups.KVKEnvironment) (*applookups.SettingsView, error)
	SetKVKKey(ctx context.Context, key string) (*applookups.SettingsView, error)
	RemoveKVKKey(ctx context.Context) (*applookups.SettingsView, error)
	TestKVK(ctx context.Context) error
	SetKVKWebsite(ctx context.Context, on bool) (*applookups.SettingsView, error)
	CheckKVKWebsite(ctx context.Context) error
	CheckVAT(ctx context.Context, number string) (*applookups.VATCheckResult, error)
	VATCheck(ctx context.Context, number string) (*applookups.VATCheckResult, error)
	SearchKVK(ctx context.Context, q string) ([]lookups.KVKResult, error)
	KVKProfile(ctx context.Context, kvkNumber, establishment string) (*lookups.KVKProfile, error)
}

type Handler struct{ svc service }

func NewHandler(svc service) *Handler { return &Handler{svc: svc} }

var _ genlookups.ServerInterface = (*Handler)(nil)

// Register mounts the lookup routes on rg, calling the real VIES, KVK API
// and KVK website.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, secret string) {
	repo := repositories.NewLookupRepo()
	svc := applookups.NewService(db, repo, repo, vies.New(), kvk.New(), kvkweb.Shared(), secret, outbox)
	genlookups.RegisterHandlers(rg, NewHandler(svc))
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, lookups.ErrForbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.Is(err, lookups.ErrVATCheckNotFound), errors.Is(err, lookups.ErrKVKNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, lookups.ErrVIESOff), errors.Is(err, lookups.ErrKVKOff), errors.Is(err, lookups.ErrKVKNotSetUp),
		errors.Is(err, lookups.ErrKVKKeyRejected):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, lookups.ErrKVKEnvironment), errors.Is(err, lookups.ErrKVKKeyInvalid), errors.Is(err, lookups.ErrVATNumberInvalid),
		errors.Is(err, lookups.ErrKVKQueryInvalid), errors.Is(err, lookups.ErrKVKNumberInvalid):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, lookups.ErrVIESRateLimited), errors.Is(err, lookups.ErrKVKRateLimited):
		middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", err)
	case errors.Is(err, lookups.ErrVIESUnavailable), errors.Is(err, lookups.ErrKVKUnavailable), errors.Is(err, lookups.ErrKVKBlocked):
		middleware.FailErr(c, http.StatusServiceUnavailable, "UNAVAILABLE", err)
	default:
		log.Printf("lookups: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}

func (h *Handler) GetLookupAvailability(c *gin.Context) {
	av, err := h.svc.Availability(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genlookups.LookupAvailabilityResponse{Data: &genlookups.LookupAvailability{Vies: av.VIES, Kvk: av.KVK,
		KvkSource: genlookups.KvkSource(av.KVKSource)}})
}

func (h *Handler) settings(c *gin.Context, v *applookups.SettingsView, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genlookups.LookupSettingsResponse{Data: &genlookups.LookupSettings{
		ViesEnabled: v.VIESEnabled, KvkEnabled: v.KVKEnabled, KvkEnvironment: genlookups.KvkEnvironment(v.KVKEnvironment),
		KvkReady: v.KVKReady, KvkKeySetAt: v.KVKKeySetAt, KvkKeyFingerprint: v.KVKKeyFingerprint,
		KvkWebsiteEnabled: v.KVKWebsiteEnabled, KvkSource: genlookups.KvkSource(v.KVKSource),
	}})
}

func (h *Handler) GetLookupSettings(c *gin.Context) {
	v, err := h.svc.Settings(c.Request.Context())
	h.settings(c, v, err)
}

func (h *Handler) UpdateLookupSettings(c *gin.Context) {
	var req genlookups.LookupSettingsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "INVALID_REQUEST", err)
		return
	}
	v, err := h.svc.UpdateSettings(c.Request.Context(), req.ViesEnabled, req.KvkEnabled, lookups.KVKEnvironment(req.KvkEnvironment))
	h.settings(c, v, err)
}

func (h *Handler) SetKvkKey(c *gin.Context) {
	var req genlookups.KvkKeyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "INVALID_REQUEST", err)
		return
	}
	v, err := h.svc.SetKVKKey(c.Request.Context(), req.ApiKey)
	h.settings(c, v, err)
}

func (h *Handler) RemoveKvkKey(c *gin.Context) {
	v, err := h.svc.RemoveKVKKey(c.Request.Context())
	h.settings(c, v, err)
}

func (h *Handler) TestKvkKey(c *gin.Context) {
	if err := h.svc.TestKVK(c.Request.Context()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) SetKvkWebsiteSearch(c *gin.Context) {
	var req genlookups.KvkWebsiteSearchInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "INVALID_REQUEST", err)
		return
	}
	v, err := h.svc.SetKVKWebsite(c.Request.Context(), req.Enabled)
	h.settings(c, v, err)
}

func (h *Handler) CheckKvkWebsiteSearch(c *gin.Context) {
	if err := h.svc.CheckKVKWebsite(c.Request.Context()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) check(c *gin.Context, r *applookups.VATCheckResult, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genlookups.VatCheckResponse{Data: &genlookups.VatCheck{
		VatNumber: r.VATNumber, Valid: r.Valid, Name: r.Name, Address: r.Address, CheckedAt: r.CheckedAt,
	}})
}

func (h *Handler) CheckVatNumber(c *gin.Context) {
	var req genlookups.VatCheckInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "INVALID_REQUEST", err)
		return
	}
	r, err := h.svc.CheckVAT(c.Request.Context(), req.VatNumber)
	h.check(c, r, err)
}

func (h *Handler) GetVatCheck(c *gin.Context, vatNumber string) {
	r, err := h.svc.VATCheck(c.Request.Context(), vatNumber)
	h.check(c, r, err)
}

func (h *Handler) SearchKvk(c *gin.Context, params genlookups.SearchKvkParams) {
	list, err := h.svc.SearchKVK(c.Request.Context(), params.Q)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genlookups.KvkResult, len(list))
	for i, r := range list {
		out[i] = genlookups.KvkResult{KvkNumber: r.KVKNumber, EstablishmentNumber: r.EstablishmentNumber, Name: r.Name,
			Street: r.Street, City: r.City, Main: r.Main}
	}
	c.JSON(http.StatusOK, genlookups.KvkSearchResponse{Data: &out})
}

func (h *Handler) GetKvkProfile(c *gin.Context, kvkNumber string, params genlookups.GetKvkProfileParams) {
	est := ""
	if params.EstablishmentNumber != nil {
		est = *params.EstablishmentNumber
	}
	p, err := h.svc.KVKProfile(c.Request.Context(), kvkNumber, est)
	if err != nil {
		fail(c, err)
		return
	}
	names := p.TradeNames
	if names == nil {
		names = []string{}
	}
	c.JSON(http.StatusOK, genlookups.KvkProfileResponse{Data: &genlookups.KvkProfile{
		KvkNumber: p.KVKNumber, EstablishmentNumber: p.EstablishmentNumber, Name: p.Name, TradeNames: names, LegalForm: p.LegalForm,
		Address: genlookups.KvkAddress{Street: p.Address.Street, HouseNumber: p.Address.FullHouseNumber(), PostalCode: p.Address.PostalCode,
			City: p.Address.City, Country: p.Address.Country},
	}})
}
