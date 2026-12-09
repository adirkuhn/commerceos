package deliveries

import (
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) ListCouriers(c *gin.Context) {
	list, err := h.uc.Couriers.List(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	out := make([]gendeliveries.Courier, 0, len(list))
	for i := range list {
		out = append(out, toGenCourier(&list[i]))
	}
	c.JSON(http.StatusOK, gendeliveries.CourierListResponse{Data: out})
}

func (h *Handler) GetCourier(c *gin.Context, id openapi_types.UUID) {
	courier, err := h.uc.Couriers.Get(c.Request.Context(), id.String())
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.CourierResponse{Data: toGenCourier(courier)})
}

func (h *Handler) CreateCourier(c *gin.Context) {
	var req gendeliveries.CourierInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	courier, err := h.uc.Couriers.Create(c.Request.Context(), fromGenCourierInput(req))
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusCreated, gendeliveries.CourierResponse{Data: toGenCourier(courier)})
}

func (h *Handler) UpdateCourier(c *gin.Context, id openapi_types.UUID) {
	var req gendeliveries.CourierInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	courier, err := h.uc.Couriers.Update(c.Request.Context(), id.String(), fromGenCourierInput(req))
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.CourierResponse{Data: toGenCourier(courier)})
}

func (h *Handler) DeleteCourier(c *gin.Context, id openapi_types.UUID) {
	if mapError(c, h.uc.Couriers.Delete(c.Request.Context(), id.String())) != nil {
		return
	}
	c.Status(http.StatusNoContent)
}
