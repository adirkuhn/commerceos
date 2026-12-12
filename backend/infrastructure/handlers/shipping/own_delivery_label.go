package shipping

import (
	"context"
	"errors"
	"io"
	"net/http"

	genshipping "github.com/adirkuhn/commerceos/api/shipping"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type createOwnDeliveryLabelUseCase interface {
	Execute(ctx context.Context, in appshipping.CreateOwnDeliveryLabelInput) (*shippingDomain.Shipment, error)
}

// WithOwnDeliveryLabel wires the own-delivery label.
func (h *Handler) WithOwnDeliveryLabel(uc createOwnDeliveryLabelUseCase) *Handler {
	h.ownDeliveryLabel = uc
	return h
}

func (h *Handler) CreateOwnDeliveryLabel(c *gin.Context, salesOrderId openapi_types.UUID) {
	if h.ownDeliveryLabel == nil {
		middleware.Fail(c, http.StatusNotFound, "not_found", "not found")
		return
	}
	in := appshipping.CreateOwnDeliveryLabelInput{SalesOrderID: salesOrderId.String()}
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		in.UserID = claims.UserID
	}
	// The body is optional: without one the order's own address is used.
	var req genshipping.CreateOwnDeliveryLabelJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.Packages != nil {
		in.Packages = *req.Packages
	}
	if req.Recipient != nil {
		r := recipientInput(*req.Recipient)
		in.Recipient = &r
	}
	shipment, err := h.ownDeliveryLabel.Execute(c.Request.Context(), in)
	if err != nil {
		mapErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": shipmentToResponse(*shipment), "error": nil})
}
