package oms

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/orderbulk"
	"github.com/adirkuhn/commerceos/domain/bulk"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// orderDocumentsUC prints and sends order confirmations
// (application/documents).
type orderDocumentsUC interface {
	OrderPDF(ctx context.Context, id string) (*appdocuments.File, error)
	DocumentEmail(ctx context.Context, kind appdocuments.SendKind, id string) (*appdocuments.DocumentEmail, error)
	SendDocument(ctx context.Context, kind appdocuments.SendKind, id string, in docsend.Request) (*docsend.Send, error)
	DocumentSends(ctx context.Context, kind appdocuments.SendKind, id string) ([]docsend.Send, error)
	CancelDocumentSend(ctx context.Context, kind appdocuments.SendKind, id, sendID string) (*docsend.Send, error)
}

// orderBulkUC sends or prints many order confirmations at once
// (application/orderbulk).
type orderBulkUC interface {
	Send(ctx context.Context, ids []string, key string) ([]bulk.Outcome, error)
	MarkSent(ctx context.Context, ids []string, key string) ([]bulk.Outcome, error)
	PDFs(ctx context.Context, ids []string) (*appdocuments.File, []bulk.Outcome, error)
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

// orderSenderUC is appoms.SetOrderSenderUseCase.
type orderSenderUC interface {
	Execute(ctx context.Context, id string, identityID *string) error
}

// WithSender wires PUT /sales-orders/{id}/sender-identity.
func (h *Handler) WithSender(uc orderSenderUC) *Handler {
	h.sender = uc
	return h
}

func (h *Handler) SetSalesOrderSenderIdentity(c *gin.Context, id genoms.Id) {
	var req genoms.SetSalesOrderSenderIdentityJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if err := mapError(c, h.sender.Execute(c.Request.Context(), id, uuidString(req.SenderIdentityId))); err != nil {
		return
	}
	c.Status(http.StatusNoContent)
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

// WithDocuments wires /sales-orders/{id}/pdf, /send, /sends and /email,
// and the bulk send and PDF actions.
func (h *Handler) WithDocuments(uc orderDocumentsUC) *Handler {
	h.documents = uc
	h.orderBulk = orderbulk.New(uc)
	return h
}

// WithOrderBulk replaces the bulk send and PDF actions (tests).
func (h *Handler) WithOrderBulk(uc orderBulkUC) *Handler {
	h.orderBulk = uc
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
	var req genoms.OrderSendInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := docsend.Request{Method: docsend.Method(req.Method), ScheduledFor: req.ScheduledFor, IdempotencyKey: strOrEmpty(req.IdempotencyKey)}
	if req.Recipients != nil {
		in.Recipients = *req.Recipients
	}
	if req.Subject != nil {
		in.Subject = *req.Subject
	}
	if req.Body != nil {
		in.Body = *req.Body
	}
	s, err := h.documents.SendDocument(c.Request.Context(), appdocuments.SendOrder, id, in)
	if err != nil {
		sendFail(c, err)
		return
	}
	data := toGenOrderSend(*s)
	c.JSON(http.StatusCreated, genoms.OrderSendResponse{Data: &data})
}

func (h *Handler) ListSalesOrderSends(c *gin.Context, id genoms.Id) {
	if _, err := h.documents.DocumentEmail(c.Request.Context(), appdocuments.SendOrder, id); err != nil {
		sendFail(c, err)
		return
	}
	list, err := h.documents.DocumentSends(c.Request.Context(), appdocuments.SendOrder, id)
	if err != nil {
		sendFail(c, err)
		return
	}
	data := make([]genoms.OrderSend, len(list))
	for i, s := range list {
		data[i] = toGenOrderSend(s)
	}
	c.JSON(http.StatusOK, genoms.OrderSendListResponse{Data: &data})
}

func (h *Handler) CancelSalesOrderSend(c *gin.Context, id genoms.Id, sendID string) {
	s, err := h.documents.CancelDocumentSend(c.Request.Context(), appdocuments.SendOrder, id, sendID)
	if err != nil {
		sendFail(c, err)
		return
	}
	data := toGenOrderSend(*s)
	c.JSON(http.StatusOK, genoms.OrderSendResponse{Data: &data})
}

func (h *Handler) GetSalesOrderEmail(c *gin.Context, id genoms.Id) {
	e, err := h.documents.DocumentEmail(c.Request.Context(), appdocuments.SendOrder, id)
	if err != nil {
		sendFail(c, err)
		return
	}
	to := e.To
	if to == nil {
		to = []string{}
	}
	out := genoms.OrderEmail{To: to, Subject: e.Subject, Body: e.Body, Language: e.Language}
	if e.TemplateKey != "" {
		key := genoms.OrderEmailTemplateKey(e.TemplateKey)
		out.TemplateKey = &key
	}
	c.JSON(http.StatusOK, genoms.OrderEmailResponse{Data: &out})
}

func (h *Handler) BulkSendSalesOrders(c *gin.Context) {
	h.runOrderBulk(c, func(in genoms.OrderBulkInput) ([]bulk.Outcome, error) {
		return h.orderBulk.Send(c.Request.Context(), in.Ids, strOrEmpty(in.IdempotencyKey))
	})
}

func (h *Handler) BulkMarkSalesOrdersSent(c *gin.Context) {
	h.runOrderBulk(c, func(in genoms.OrderBulkInput) ([]bulk.Outcome, error) {
		return h.orderBulk.MarkSent(c.Request.Context(), in.Ids, strOrEmpty(in.IdempotencyKey))
	})
}

func (h *Handler) BulkSalesOrderPdfs(c *gin.Context) {
	var in genoms.OrderBulkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	f, outcomes, err := h.orderBulk.PDFs(c.Request.Context(), in.Ids)
	if err != nil {
		bulkFail(c, err)
		return
	}
	if f == nil {
		bulkFail(c, bulk.ErrNoPDF)
		return
	}
	var left []string
	for _, o := range outcomes {
		if !o.OK() {
			logBulkInternal(o)
			left = append(left, o.ID)
		}
	}
	if len(left) > 0 {
		c.Header("X-Sales-Orders-Left-Out", strings.Join(left, ","))
	}
	c.Header("Content-Disposition", contentdisposition.Format("attachment", f.Name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/zip", f.Data)
}

func (h *Handler) runOrderBulk(c *gin.Context, run func(in genoms.OrderBulkInput) ([]bulk.Outcome, error)) {
	var in genoms.OrderBulkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	outcomes, err := run(in)
	if err != nil {
		bulkFail(c, err)
		return
	}
	data := make([]genoms.OrderBulkOutcome, len(outcomes))
	for i, o := range outcomes {
		logBulkInternal(o)
		data[i] = genoms.OrderBulkOutcome{Id: o.ID, Ok: o.OK()}
		if code := o.Code(); code != "" {
			data[i].ErrorCode = &code
		}
	}
	c.JSON(http.StatusOK, genoms.OrderBulkResponse{Data: data})
}

// bulkFail answers for a selection refused as a whole.
func bulkFail(c *gin.Context, err error) {
	if errors.Is(err, bulk.ErrEmpty) || errors.Is(err, bulk.ErrTooMany) || errors.Is(err, bulk.ErrNoPDF) {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	_ = mapError(c, err)
}

// sendFail answers for what sending refused, else the order's own errors.
func sendFail(c *gin.Context, err error) {
	if !dochttp.SendError(c, err) {
		_ = mapError(c, err)
	}
}

func toGenOrderSend(s docsend.Send) genoms.OrderSend {
	out := genoms.OrderSend{Id: s.ID, Method: genoms.OrderSendMethod(s.Method), ScheduledFor: s.ScheduledFor, SentAt: s.SentAt,
		FailedAt: s.FailedAt, CancelledAt: s.CancelledAt, Waiting: s.Waiting(), State: genoms.OrderSendState(s.State(time.Now())),
		CreatedAt: s.CreatedAt}
	if len(s.Recipients) > 0 {
		r := s.Recipients
		out.Recipients = &r
	}
	return out
}

// logBulkInternal logs an order a bulk action failed on without a reason
// the shop can act on.
func logBulkInternal(o bulk.Outcome) {
	if o.Code() == "INTERNAL" {
		log.Printf("sales orders bulk: order %s: %v", o.ID, o.Err)
	}
}
