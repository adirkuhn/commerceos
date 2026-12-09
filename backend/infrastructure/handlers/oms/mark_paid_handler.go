package oms

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// MarkPaidUC is appoms.SalesOrderPaymentUseCase's staff action.
type MarkPaidUC interface {
	MarkPaid(ctx context.Context, salesOrderID, userID string) (*omsDomain.SalesOrder, error)
}

func (h *Handler) WithMarkPaid(uc MarkPaidUC) *Handler {
	h.markPaid = uc
	return h
}

// MarkSalesOrderPaid -- see appoms.SalesOrderPaymentUseCase.MarkPaid.
func (h *Handler) MarkSalesOrderPaid(c *gin.Context, id genoms.Id) {
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	order, err := h.markPaid.MarkPaid(c.Request.Context(), id, userID)
	if err := mapError(c, err); err != nil {
		return
	}
	resp, ok := h.genSalesOrder(c, *order)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, genoms.SalesOrderResponse{Data: &resp})
}
