package invoices

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) SendInvoice(c *gin.Context, id string) {
	var req geninvoices.InvoiceSendInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := invoices.SendRequest{Method: invoices.SendMethod(req.Method), Subject: deref(req.Subject), Body: deref(req.Body),
		AttachUBL: req.AttachUbl != nil && *req.AttachUbl, ScheduledFor: req.ScheduledFor, IdempotencyKey: deref(req.IdempotencyKey)}
	if req.Recipients != nil {
		in.Recipients = *req.Recipients
	}
	s, err := h.docs.SendIssued(c.Request.Context(), id, in)
	if err != nil {
		if !dochttp.SendError(c, err) {
			fail(c, err)
		}
		return
	}
	data := toSend(*s)
	c.JSON(http.StatusCreated, geninvoices.InvoiceSendResponse{Data: &data})
}

func (h *Handler) ListInvoiceSends(c *gin.Context, id string) {
	list, err := h.docs.InvoiceSends(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]geninvoices.InvoiceSend, len(list))
	for i, s := range list {
		data[i] = toSend(s)
	}
	c.JSON(http.StatusOK, geninvoices.InvoiceSendListResponse{Data: &data})
}

func (h *Handler) CancelInvoiceSend(c *gin.Context, id string, sendID string) {
	s, err := h.docs.CancelSend(c.Request.Context(), id, sendID)
	if err != nil {
		fail(c, err)
		return
	}
	data := toSend(*s)
	c.JSON(http.StatusOK, geninvoices.InvoiceSendResponse{Data: &data})
}

func (h *Handler) GetInvoiceEmail(c *gin.Context, id string) {
	e, err := h.docs.InvoiceEmail(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	values := make(map[string]string, len(e.Values))
	for k, v := range e.Values {
		values[string(k)] = v
	}
	to := e.To
	if to == nil {
		to = []string{}
	}
	out := geninvoices.InvoiceEmail{To: to, Subject: e.Subject, Body: e.Body,
		Language: e.Language, Values: values, WorkflowId: e.Workflow.ID, WorkflowName: e.Workflow.Name}
	if e.TemplateKey != "" {
		key := geninvoices.InvoiceEmailTemplateKey(e.TemplateKey)
		out.TemplateKey = &key
	}
	c.JSON(http.StatusOK, geninvoices.InvoiceEmailResponse{Data: &out})
}

func (h *Handler) GetInvoiceUbl(c *gin.Context, id string) {
	f, err := h.docs.InvoiceUBL(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", contentdisposition.Format("attachment", f.Name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/xml", f.Data)
}

func toSend(s invoices.Send) geninvoices.InvoiceSend {
	out := geninvoices.InvoiceSend{Id: s.ID, Method: geninvoices.InvoiceSendMethod(s.Method), AttachUbl: s.AttachUBL,
		ScheduledFor: s.ScheduledFor, SentAt: s.SentAt, FailedAt: s.FailedAt, CancelledAt: s.CancelledAt, Waiting: s.Waiting(),
		State: geninvoices.InvoiceSendState(s.State(time.Now())), CreatedAt: s.CreatedAt}
	if len(s.Recipients) > 0 {
		to := append([]string(nil), s.Recipients...)
		out.Recipients = &to
	}
	return out
}
