package deliveries

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) GetDeliverySettings(c *gin.Context) {
	s, err := h.uc.GetSettings.Execute(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	writeSettings(c, s)
}

func (h *Handler) UpdateDeliverySettings(c *gin.Context) {
	var req gendeliveries.UpdateDeliverySettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appdeliveries.UpdateSettingsInput{
		OwnDeliveryMethods:   req.OwnDeliveryMethods,
		ColdChainCategoryIDs: make([]string, len(req.ColdChainCategoryIds)),
	}
	for i, id := range req.ColdChainCategoryIds {
		in.ColdChainCategoryIDs[i] = id.String()
	}
	s, err := h.uc.UpdateSettings.Execute(c.Request.Context(), in)
	if mapError(c, err) != nil {
		return
	}
	writeSettings(c, s)
}

func writeSettings(c *gin.Context, s *deliveriesDomain.Settings) {
	out := gendeliveries.DeliverySettings{
		OwnDeliveryMethods:   append([]string{}, s.OwnDeliveryMethods...),
		ColdChainCategoryIds: make([]openapi_types.UUID, 0, len(s.ColdChainCategoryIDs)),
	}
	for _, raw := range s.ColdChainCategoryIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			err = fmt.Errorf("cold chain category id %q: %w", raw, err)
		}
		if mapError(c, err) != nil {
			return
		}
		out.ColdChainCategoryIds = append(out.ColdChainCategoryIds, id)
	}
	c.JSON(http.StatusOK, gendeliveries.DeliverySettingsResponse{Data: out})
}
