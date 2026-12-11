package shipping

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type createOwnDeliveryLabelUseCase interface {
	Execute(ctx context.Context, salesOrderID, userID string) (*shippingDomain.Shipment, error)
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
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	shipment, err := h.ownDeliveryLabel.Execute(c.Request.Context(), salesOrderId.String(), userID)
	if err != nil {
		mapErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": shipmentToResponse(*shipment), "error": nil})
}
