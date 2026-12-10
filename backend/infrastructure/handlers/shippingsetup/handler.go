// Package shippingsetup wires the Shipping module's setup API (see
// api/shippingsetup's doc comment) to its use cases.
package shippingsetup

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	gensetup "github.com/adirkuhn/commerceos/api/shippingsetup"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	"github.com/adirkuhn/commerceos/domain/outbox"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/carriers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type carriersUC interface {
	List(ctx context.Context) ([]shippingDomain.CarrierInfo, error)
	Create(ctx context.Context, name string) (*shippingDomain.CustomCarrier, error)
	Rename(ctx context.Context, id, name string) (*shippingDomain.CustomCarrier, error)
	Delete(ctx context.Context, id string) error
}

type providersUC interface {
	List(ctx context.Context) ([]appshipping.ShippingProvider, error)
	SetEnabled(ctx context.Context, id string, enabled bool) error
}

type mappingsUC interface {
	List(ctx context.Context) ([]shippingDomain.MethodMapping, error)
	Create(ctx context.Context, in shippingDomain.MethodMappingInput) (*shippingDomain.MethodMapping, error)
	Update(ctx context.Context, id string, in shippingDomain.MethodMappingInput) (*shippingDomain.MethodMapping, error)
	Delete(ctx context.Context, id string) error
	Suggest(ctx context.Context, shippingMethod string) (shippingDomain.Suggestion, error)
}

// UseCases is every use case the handler calls.
type UseCases struct {
	Carriers  carriersUC
	Providers providersUC
	Mappings  mappingsUC
}

type Handler struct{ uc UseCases }

func NewHandler(uc UseCases) *Handler { return &Handler{uc: uc} }

var _ gensetup.ServerInterface = (*Handler)(nil)

// Register wires the use cases on the real adapters.
func Register(rg gin.IRouter, db *gorm.DB, outboxRepo outbox.Repository) {
	connRepo := repositories.NewConnectionRepo(db)
	support := carriers.NewDefaultRegistry()
	customCarriers := repositories.NewCustomCarrierRepo(db)
	mappings := repositories.NewMethodMappingRepo(db)
	prefs := repositories.NewShippingPreferencesRepo(db)
	gensetup.RegisterHandlers(rg, NewHandler(UseCases{
		Carriers:  appshipping.NewCarriersUseCase(db, customCarriers, mappings, outboxRepo, time.Now),
		Providers: appshipping.NewShippingProvidersUseCase(db, connRepo, support, prefs, outboxRepo, time.Now),
		Mappings:  appshipping.NewMethodMappingsUseCase(db, mappings, customCarriers, connRepo, support, prefs, outboxRepo, time.Now),
	}))
}

func (h *Handler) ListCarriers(c *gin.Context) {
	list, err := h.uc.Carriers.List(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	out := make([]gensetup.Carrier, 0, len(list))
	for _, ci := range list {
		out = append(out, carrierOut(ci))
	}
	c.JSON(http.StatusOK, gensetup.CarrierListResponse{Data: out})
}

func (h *Handler) CreateCarrier(c *gin.Context) {
	var req gensetup.CarrierInput
	if !bind(c, &req) {
		return
	}
	cc, err := h.uc.Carriers.Create(c.Request.Context(), req.Name)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusCreated, gensetup.CarrierResponse{Data: carrierOut(cc.Info())})
}

func (h *Handler) RenameCarrier(c *gin.Context, id openapi_types.UUID) {
	var req gensetup.CarrierInput
	if !bind(c, &req) {
		return
	}
	cc, err := h.uc.Carriers.Rename(c.Request.Context(), id.String(), req.Name)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gensetup.CarrierResponse{Data: carrierOut(cc.Info())})
}

func (h *Handler) DeleteCarrier(c *gin.Context, id openapi_types.UUID) {
	if mapError(c, h.uc.Carriers.Delete(c.Request.Context(), id.String())) != nil {
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) ListShippingProviders(c *gin.Context) {
	h.writeProviders(c)
}

func (h *Handler) SetShippingProviderEnabled(c *gin.Context, id string) {
	var req gensetup.ProviderEnabledInput
	if !bind(c, &req) {
		return
	}
	if mapError(c, h.uc.Providers.SetEnabled(c.Request.Context(), id, req.Enabled)) != nil {
		return
	}
	h.writeProviders(c)
}

func (h *Handler) writeProviders(c *gin.Context) {
	list, err := h.uc.Providers.List(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	out := make([]gensetup.Provider, 0, len(list))
	for _, p := range list {
		keys := make([]string, 0, len(p.Carriers))
		for _, k := range p.Carriers {
			keys = append(keys, string(k))
		}
		out = append(out, gensetup.Provider{Id: p.ID, Kind: string(p.Kind), StoreUrl: p.StoreURL, Enabled: p.Enabled, Carriers: keys})
	}
	c.JSON(http.StatusOK, gensetup.ProviderListResponse{Data: out})
}

func (h *Handler) ListMethodMappings(c *gin.Context) {
	list, err := h.uc.Mappings.List(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	out := make([]gensetup.MethodMapping, 0, len(list))
	for _, m := range list {
		out = append(out, mappingOut(m))
	}
	c.JSON(http.StatusOK, gensetup.MethodMappingListResponse{Data: out})
}

func (h *Handler) CreateMethodMapping(c *gin.Context) {
	var req gensetup.MethodMappingInput
	if !bind(c, &req) {
		return
	}
	m, err := h.uc.Mappings.Create(c.Request.Context(), mappingIn(req))
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusCreated, gensetup.MethodMappingResponse{Data: mappingOut(*m)})
}

func (h *Handler) UpdateMethodMapping(c *gin.Context, id openapi_types.UUID) {
	var req gensetup.MethodMappingInput
	if !bind(c, &req) {
		return
	}
	m, err := h.uc.Mappings.Update(c.Request.Context(), id.String(), mappingIn(req))
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gensetup.MethodMappingResponse{Data: mappingOut(*m)})
}

func (h *Handler) DeleteMethodMapping(c *gin.Context, id openapi_types.UUID) {
	if mapError(c, h.uc.Mappings.Delete(c.Request.Context(), id.String())) != nil {
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) SuggestShipping(c *gin.Context, params gensetup.SuggestShippingParams) {
	s, err := h.uc.Mappings.Suggest(c.Request.Context(), params.ShippingMethod)
	if mapError(c, err) != nil {
		return
	}
	out := gensetup.Suggestion{Mapped: s.Mapped}
	if s.Mapped {
		carrier := string(s.Carrier)
		out.Carrier = &carrier
		if s.ProviderID != "" {
			out.ProviderId = &s.ProviderID
		}
		if s.CarrierID != nil {
			id := int(*s.CarrierID)
			out.CarrierId = &id
		}
	}
	c.JSON(http.StatusOK, gensetup.SuggestionResponse{Data: out})
}

func bind(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return false
	}
	return true
}

func carrierOut(ci shippingDomain.CarrierInfo) gensetup.Carrier {
	return gensetup.Carrier{Key: string(ci.Key), Name: ci.Name, BuiltIn: ci.BuiltIn}
}

func mappingIn(req gensetup.MethodMappingInput) shippingDomain.MethodMappingInput {
	return shippingDomain.MethodMappingInput{ShippingMethod: req.ShippingMethod, Carrier: shippingDomain.CarrierKey(req.Carrier), Providers: req.Providers}
}

func mappingOut(m shippingDomain.MethodMapping) gensetup.MethodMapping {
	return gensetup.MethodMapping{Id: toUUID(m.ID), ShippingMethod: m.ShippingMethod, Carrier: string(m.Carrier), Providers: m.Providers,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// toUUID turns a stored id (a uuid column) into the API's uuid; a value
// that isn't one is logged and sent as the nil uuid.
func toUUID(id string) openapi_types.UUID {
	u, err := uuid.Parse(id)
	if err != nil {
		log.Printf("shippingsetup: stored id %q is not a uuid: %v", id, err)
		return uuid.Nil
	}
	return u
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, shippingDomain.ErrShippingConfigForbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.Is(err, shippingDomain.ErrCarrierNotFound), errors.Is(err, shippingDomain.ErrMappingNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, shippingDomain.ErrCarrierNameTaken), errors.Is(err, shippingDomain.ErrCarrierInUse),
		errors.Is(err, shippingDomain.ErrMappingMethodTaken):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, shippingDomain.ErrCarrierNameRequired), errors.Is(err, shippingDomain.ErrMappingMethodRequired),
		errors.Is(err, shippingDomain.ErrMappingCarrierUnknown), errors.Is(err, shippingDomain.ErrMappingProvidersRequired),
		errors.Is(err, shippingDomain.ErrMappingProviderUnknown), errors.Is(err, shippingDomain.ErrMappingProviderRepeated),
		errors.Is(err, shippingDomain.ErrMappingProviderCantShip):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("shippingsetup: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
