package oms

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/errs"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// PaymentRemovalUC is appoms.SalesOrderPaymentRemovalUseCase's order side.
type PaymentRemovalUC interface {
	Check(ctx context.Context, salesOrderID string) (*appoms.PaymentRemovalCheck, error)
	RemoveFromOrder(ctx context.Context, salesOrderID, userID string) (*omsDomain.SalesOrder, error)
}

func (h *Handler) WithPaymentRemoval(uc PaymentRemovalUC) *Handler {
	h.paymentRemoval = uc
	return h
}

// RemoveSalesOrderPayment -- see appoms.SalesOrderPaymentRemovalUseCase.RemoveFromOrder.
func (h *Handler) RemoveSalesOrderPayment(c *gin.Context, id genoms.Id) {
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	order, err := h.paymentRemoval.RemoveFromOrder(c.Request.Context(), id, userID)
	if err := mapError(c, err); err != nil {
		return
	}
	resp, ok := h.genSalesOrder(c, *order)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, genoms.SalesOrderResponse{Data: &resp})
}

// GetSalesOrderPaymentRemoval -- see appoms.SalesOrderPaymentRemovalUseCase.Check.
func (h *Handler) GetSalesOrderPaymentRemoval(c *gin.Context, id genoms.Id) {
	check, err := h.paymentRemoval.Check(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	out := genoms.PaymentRemoval{Allowed: check.Refusal == nil, InvoicePaymentIds: check.InvoicePaymentIDs}
	if out.InvoicePaymentIds == nil {
		out.InvoicePaymentIds = []string{}
	}
	if check.Refusal != nil {
		out.Code, out.Message, _ = errs.CodeOf(check.Refusal)
	}
	if check.Invoice != nil {
		out.InvoiceId, out.InvoiceNumber = &check.Invoice.ID, &check.Invoice.Number
	}
	c.JSON(http.StatusOK, genoms.PaymentRemovalResponse{Data: &out})
}
