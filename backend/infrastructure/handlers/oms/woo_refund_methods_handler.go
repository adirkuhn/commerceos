package oms

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// WooRefundMethodsUC is appoms.WooRefundMethodsUseCase.
type WooRefundMethodsUC interface {
	List(ctx context.Context) ([]omsDomain.WooRefundMethodEntry, error)
	Update(ctx context.Context, in []appoms.WooRefundMethodInput) ([]omsDomain.WooRefundMethodEntry, error)
}

var errWooRefundMethodsNotWired = errors.New("omsHandler: WooCommerce refund methods not wired (call WithWooRefundMethods)")

// WithWooRefundMethods wires the per payment method WooCommerce refund settings.
func (h *Handler) WithWooRefundMethods(uc WooRefundMethodsUC) *Handler {
	h.wooRefundMethods = uc
	return h
}

// maxWooRefundMethodChanges is the request's maxItems.
const maxWooRefundMethodChanges = 50

func toGenWooRefundMethods(list []omsDomain.WooRefundMethodEntry) genoms.WooCommerceRefundMethodsResponse {
	out := make([]genoms.WooCommerceRefundMethod, len(list))
	for i, m := range list {
		out[i] = genoms.WooCommerceRefundMethod{
			PaymentMethod: m.PaymentMethod, Title: m.Title, Orders: m.Orders, Mode: genoms.WooCommerceRefundMode(m.Mode),
			MaxOrderAgeDays: m.MaxOrderAgeDays, RecheckAfterHours: m.RecheckAfterHours, Saved: m.Saved,
		}
	}
	return genoms.WooCommerceRefundMethodsResponse{Data: &out}
}

// ListWooCommerceRefundMethods -- see appoms.WooRefundMethodsUseCase.List.
func (h *Handler) ListWooCommerceRefundMethods(c *gin.Context) {
	if h.wooRefundMethods == nil {
		_ = mapError(c, errWooRefundMethodsNotWired)
		return
	}
	list, err := h.wooRefundMethods.List(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, toGenWooRefundMethods(list))
}

// UpdateWooCommerceRefundMethods -- see appoms.WooRefundMethodsUseCase.Update.
func (h *Handler) UpdateWooCommerceRefundMethods(c *gin.Context) {
	if h.wooRefundMethods == nil {
		_ = mapError(c, errWooRefundMethodsNotWired)
		return
	}
	var req genoms.UpdateWooCommerceRefundMethodsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if len(req.Methods) > maxWooRefundMethodChanges {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "at most 50 payment methods at once")
		return
	}
	in := make([]appoms.WooRefundMethodInput, len(req.Methods))
	for i, m := range req.Methods {
		in[i] = appoms.WooRefundMethodInput{PaymentMethod: m.PaymentMethod, Mode: m.Mode, MaxOrderAgeDays: m.MaxOrderAgeDays, RecheckAfterHours: m.RecheckAfterHours}
	}
	list, err := h.wooRefundMethods.Update(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, toGenWooRefundMethods(list))
}
