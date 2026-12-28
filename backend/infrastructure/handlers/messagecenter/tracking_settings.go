package messagecenter

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type trackingSettingsUC interface {
	Get(ctx context.Context) (mcDomain.TrackingSettings, error)
	Update(ctx context.Context, in mcDomain.TrackingSettings) (mcDomain.TrackingSettings, error)
}

// WithTrackingSettings adds which orders get the parcel messages (#343).
func (h *Handler) WithTrackingSettings(uc trackingSettingsUC) *Handler {
	h.trackingSettings = uc
	return h
}

func (h *Handler) GetTrackingSettings(c *gin.Context) {
	s, err := h.trackingSettings.Get(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, genmc.TrackingSettings{Woocommerce: s.WooCommerce, WoocommerceRefunds: s.WooCommerceRefunds})
}

// trackingSettingsRequest: both switches are required, so a body without
// one never switches its messages off by leaving it out.
type trackingSettingsRequest struct {
	WooCommerce        *bool `json:"woocommerce" binding:"required"`
	WooCommerceRefunds *bool `json:"woocommerce_refunds" binding:"required"`
}

func (h *Handler) UpdateTrackingSettings(c *gin.Context) {
	var req trackingSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	s, err := h.trackingSettings.Update(c.Request.Context(), mcDomain.TrackingSettings{WooCommerce: *req.WooCommerce, WooCommerceRefunds: *req.WooCommerceRefunds})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, genmc.TrackingSettings{Woocommerce: s.WooCommerce, WoocommerceRefunds: s.WooCommerceRefunds})
}
