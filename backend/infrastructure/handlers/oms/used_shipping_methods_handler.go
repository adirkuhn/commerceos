package oms

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// UsedShippingMethodsUC is appoms.ListUsedShippingMethodsUseCase.
type UsedShippingMethodsUC interface {
	Execute(ctx context.Context) ([]omsDomain.UsedShippingMethod, error)
}

func (h *Handler) WithUsedShippingMethods(uc UsedShippingMethodsUC) *Handler {
	h.usedShippingMethods = uc
	return h
}

// ListUsedShippingMethods -- see appoms.ListUsedShippingMethodsUseCase.
func (h *Handler) ListUsedShippingMethods(c *gin.Context) {
	methods, err := h.usedShippingMethods.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]genoms.UsedShippingMethod, len(methods))
	for i, m := range methods {
		out[i] = genoms.UsedShippingMethod{Method: m.Method, Title: m.Title, Orders: m.Orders, LastUsedAt: m.LastUsedAt}
	}
	c.JSON(http.StatusOK, genoms.UsedShippingMethodsResponse{Data: out})
}
