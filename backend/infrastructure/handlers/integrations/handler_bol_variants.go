package integrations

import (
	"net/http"

	"github.com/gin-gonic/gin"

	genintegrations "github.com/adirkuhn/commerceos/api/integrations"
	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) ListBolVariantOverrides(c *gin.Context, id genintegrations.Id, productId genintegrations.ProductId) {
	list, err := h.bolVariantOverrides.List(c.Request.Context(), productId, id)
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]genintegrations.BolVariantOverride, len(list))
	for i, o := range list {
		out[i] = toGenBolVariantOverride(o)
	}
	middleware.OK(c, out)
}

func (h *Handler) SaveBolVariantOverride(c *gin.Context, id genintegrations.Id, productId genintegrations.ProductId, variantId string) {
	var req genintegrations.SaveBolVariantOverrideRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	saved, err := h.bolVariantOverrides.Save(c.Request.Context(), appchannels.SaveBolVariantOverrideInput{
		ProductID: productId, VariantID: variantId, ConnectionID: id,
		EANOverride: req.EanOverride, NameOverride: req.NameOverride,
		CustomPriceMinorUnits: req.CustomPriceMinorUnits, ReferenceOverride: req.ReferenceOverride,
	})
	if err := mapError(c, err); err != nil {
		return
	}
	if saved == nil {
		middleware.OK(c, nil)
		return
	}
	middleware.OK(c, toGenBolVariantOverride(*saved))
}

func toGenBolVariantOverride(o channelsDomain.BolVariantOverride) genintegrations.BolVariantOverride {
	return genintegrations.BolVariantOverride{
		VariantId: o.VariantID, ConnectionId: o.ConnectionID,
		EanOverride: o.EANOverride, NameOverride: o.NameOverride,
		CustomPriceMinorUnits: o.CustomPriceMinorUnits, ReferenceOverride: o.ReferenceOverride,
	}
}
