package oms

import (
	"context"
	"errors"
	"github.com/adirkuhn/commerceos/domain/locale"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
)

type previewPackingMessageUC interface {
	Execute(ctx context.Context, sessionID, note string, language locale.Locale) (*appoms.PackingCustomerMessagePreview, error)
}

type resendPackingMessageUC interface {
	Execute(ctx context.Context, salesOrderID string) error
}

// PackingMessageUCs are the packing changes message's routes (#297).
type PackingMessageUCs struct {
	Preview previewPackingMessageUC
	Resend  resendPackingMessageUC
}

var errPackingMessageNotWired = errors.New("packing customer message not wired")

// WithPackingMessage wires the review screen's preview and the order
// page's send again of the packing changes message.
func (h *Handler) WithPackingMessage(uc PackingMessageUCs) *Handler {
	h.packingMessage = uc
	return h
}

// PreviewPackingCustomerMessage -- see appoms.PreviewPackingCustomerMessageUseCase.
func (h *Handler) PreviewPackingCustomerMessage(c *gin.Context, id genoms.Id, params genoms.PreviewPackingCustomerMessageParams) {
	if h.packingMessage.Preview == nil {
		_ = mapError(c, errPackingMessageNotWired)
		return
	}
	note := ""
	if params.Note != nil {
		note = *params.Note
	}
	var language locale.Locale
	if params.Language != nil {
		language = locale.Locale(*params.Language)
	}
	got, err := h.packingMessage.Preview.Execute(c.Request.Context(), id, note, language)
	if err := mapError(c, err); err != nil {
		return
	}
	kind := genoms.PackingCustomerMessagePreviewChangeKind(got.ChangeKind)
	if got.ChangeKind == "" {
		kind = genoms.PackingCustomerMessagePreviewChangeKindNone
	}
	out := genoms.PackingCustomerMessagePreview{ChangeKind: kind, DefaultOn: got.DefaultOn, Money: genoms.PackingSettlement{
		CurrencyCode: got.Currency, RefundedMinorUnits: got.Money.RefundedMinor, AddedMinorUnits: got.Money.AddedMinor,
		ToPayBackMinorUnits: got.Money.ToPayBackMinor, StillToPayMinorUnits: got.Money.OwedMinor,
	}}
	if m := got.Message; m != nil {
		out.Message = &genoms.PackingCustomerMessage{
			State: genoms.PackingCustomerMessageState(m.State), TemplateName: m.TemplateName, Channel: m.Channel,
			Recipient: m.Recipient, Subject: m.Subject, Body: m.Body,
			Language: ptrIfSet(string(m.Language)), WantedLanguage: ptrIfSet(string(m.Wanted)),
		}
	}
	c.JSON(http.StatusOK, genoms.PackingCustomerMessagePreviewResponse{Data: &out})
}

// ResendPackingMessage -- see appoms.SendPackingCustomerMessageAgainUseCase.
func (h *Handler) ResendPackingMessage(c *gin.Context, id genoms.Id) {
	if h.packingMessage.Resend == nil {
		_ = mapError(c, errPackingMessageNotWired)
		return
	}
	if err := mapError(c, h.packingMessage.Resend.Execute(c.Request.Context(), id)); err != nil {
		return
	}
	c.JSON(http.StatusAccepted, genoms.PackingMessageQueuedResponse{Data: &genoms.PackingMessageQueued{Queued: true}})
}

// ptrIfSet is s, or nil when empty.
func ptrIfSet(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
