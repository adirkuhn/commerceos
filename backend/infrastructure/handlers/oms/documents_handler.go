package oms

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// orderDocumentsUC prints and sends order confirmations
// (application/documents).
type orderDocumentsUC interface {
	OrderPDF(ctx context.Context, id string) (*appdocuments.File, error)
	SendOrder(ctx context.Context, id string, in appdocuments.SendInput) error
}

// orderLayoutUC is appoms.SetOrderLayoutUseCase.
type orderLayoutUC interface {
	Execute(ctx context.Context, id string, layoutID *string) error
}

// WithLayout wires PUT /sales-orders/{id}/layout.
func (h *Handler) WithLayout(uc orderLayoutUC) *Handler {
	h.layout = uc
	return h
}

func (h *Handler) SetSalesOrderLayout(c *gin.Context, id genoms.Id) {
	var req genoms.SetSalesOrderLayoutJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if err := mapError(c, h.layout.Execute(c.Request.Context(), id, uuidString(req.LayoutId))); err != nil {
		return
	}
	c.Status(http.StatusNoContent)
}

// WithDocuments wires /sales-orders/{id}/pdf and /send.
func (h *Handler) WithDocuments(uc orderDocumentsUC) *Handler {
	h.documents = uc
	return h
}

func (h *Handler) GetSalesOrderPdf(c *gin.Context, id genoms.Id) {
	f, err := h.documents.OrderPDF(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	dochttp.WritePDF(c, f)
}

func (h *Handler) SendSalesOrder(c *gin.Context, id genoms.Id) {
	var req genoms.SendInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	message := ""
	if req.Message != nil {
		message = *req.Message
	}
	err := h.documents.SendOrder(c.Request.Context(), id, appdocuments.SendInput{To: req.To, Subject: req.Subject, Message: message})
	if err != nil {
		if !dochttp.SendError(c, err) {
			_ = mapError(c, err)
		}
		return
	}
	c.Status(http.StatusNoContent)
}
