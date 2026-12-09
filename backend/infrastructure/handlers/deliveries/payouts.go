package deliveries

import (
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) GetCourierStatement(c *gin.Context, id openapi_types.UUID, params gendeliveries.GetCourierStatementParams) {
	if params.To.Before(params.From.Time) {
		middleware.Fail(c, http.StatusBadRequest, "INVALID_PERIOD", "to is before from")
		return
	}
	s, err := h.uc.Payouts.Statement(c.Request.Context(), id.String(), params.From.Time, params.To.Time)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.CourierStatementResponse{Data: toGenStatement(s)})
}

func (h *Handler) ListCourierPayouts(c *gin.Context, id openapi_types.UUID) {
	list, err := h.uc.Payouts.List(c.Request.Context(), id.String())
	if mapError(c, err) != nil {
		return
	}
	out := make([]gendeliveries.Payout, 0, len(list))
	for i := range list {
		out = append(out, toGenPayout(&list[i]))
	}
	c.JSON(http.StatusOK, gendeliveries.PayoutListResponse{Data: out})
}

func (h *Handler) PayCourier(c *gin.Context) {
	var req gendeliveries.PayCourierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appdeliveries.PayInput{
		CourierID: req.CourierId.String(), From: req.From.Time, To: req.To.Time, SalesOrderIDs: uuidStrings(req.SalesOrderIds),
	}
	if req.InvoiceReference != nil {
		in.InvoiceReference = *req.InvoiceReference
	}
	if req.Note != nil {
		in.Note = *req.Note
	}
	p, err := h.uc.Payouts.Pay(c.Request.Context(), in)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusCreated, gendeliveries.PayoutResponse{Data: toGenPayout(p)})
}

func (h *Handler) GetPayout(c *gin.Context, id openapi_types.UUID) {
	p, err := h.uc.Payouts.Get(c.Request.Context(), id.String())
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.PayoutResponse{Data: toGenPayout(p)})
}

func (h *Handler) VoidPayout(c *gin.Context, id openapi_types.UUID) {
	p, err := h.uc.Payouts.Void(c.Request.Context(), id.String())
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.PayoutResponse{Data: toGenPayout(p)})
}
