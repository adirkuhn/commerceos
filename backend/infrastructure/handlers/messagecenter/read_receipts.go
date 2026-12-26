package messagecenter

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type getReadReceiptSettingsUC interface {
	Execute(ctx context.Context) (appmc.ReadReceiptSettingsView, error)
}
type updateReadReceiptSettingsUC interface {
	Execute(ctx context.Context, in mcDomain.ReadReceiptSettings) (appmc.ReadReceiptSettingsView, error)
}

// WithReadReceipts adds whether the shop asks for read receipts and
// where they go.
func (h *Handler) WithReadReceipts(get getReadReceiptSettingsUC, update updateReadReceiptSettingsUC) *Handler {
	h.getReadReceiptSettings, h.updateReadReceiptSettings = get, update
	return h
}

func (h *Handler) GetReadReceiptSettings(c *gin.Context) {
	v, err := h.getReadReceiptSettings.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenReadReceiptSettings(v))
}

// readReceiptSettingsRequest is the body, both fields required: a body
// without ask never switches receipts off by leaving it out.
type readReceiptSettingsRequest struct {
	Ask     *bool   `json:"ask" binding:"required"`
	Address *string `json:"address" binding:"required"`
}

func (h *Handler) UpdateReadReceiptSettings(c *gin.Context) {
	var req readReceiptSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	v, err := h.updateReadReceiptSettings.Execute(c.Request.Context(), mcDomain.ReadReceiptSettings{Ask: *req.Ask, Address: *req.Address})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenReadReceiptSettings(v))
}

func toGenReadReceiptSettings(v appmc.ReadReceiptSettingsView) genmc.ReadReceiptSettings {
	return genmc.ReadReceiptSettings{Ask: v.Settings.Ask, Address: v.Settings.Address, SenderAddress: v.SenderAddress, EmailInOn: v.EmailInOn}
}

func toGenReads(reads []mcDomain.SentEmailRead) []genmc.SentEmailRead {
	out := make([]genmc.SentEmailRead, len(reads))
	for i, r := range reads {
		out[i] = genmc.SentEmailRead{Recipient: r.Recipient, ReadAt: r.At}
	}
	return out
}
