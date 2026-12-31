package quotes

import (
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	genquotes "github.com/adirkuhn/commerceos/api/quotes"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/bulk"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) SendQuote(c *gin.Context, id genquotes.Id) {
	var req genquotes.QuoteSendInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := docsend.Request{Method: docsend.Method(req.Method), ScheduledFor: req.ScheduledFor, Online: flag(req.Online),
		IdempotencyKey: str(req.IdempotencyKey)}
	if req.Recipients != nil {
		in.Recipients = *req.Recipients
	}
	if req.Subject != nil {
		in.Subject = *req.Subject
	}
	if req.Body != nil {
		in.Body = *req.Body
	}
	s, err := h.uc.Documents.SendDocument(c.Request.Context(), appdocuments.SendQuote, id.String(), in)
	if err != nil {
		sendFail(c, err)
		return
	}
	data := toGenSend(*s)
	c.JSON(http.StatusCreated, genquotes.QuoteSendResponse{Data: &data})
}

func (h *Handler) ListQuoteSends(c *gin.Context, id genquotes.Id) {
	if _, err := h.uc.Get.Execute(c.Request.Context(), id.String()); mapError(c, err) != nil {
		return
	}
	list, err := h.uc.Documents.DocumentSends(c.Request.Context(), appdocuments.SendQuote, id.String())
	if err != nil {
		sendFail(c, err)
		return
	}
	data := make([]genquotes.QuoteSend, len(list))
	for i, s := range list {
		data[i] = toGenSend(s)
	}
	c.JSON(http.StatusOK, genquotes.QuoteSendListResponse{Data: &data})
}

func (h *Handler) CancelQuoteSend(c *gin.Context, id genquotes.Id, sendID string) {
	s, err := h.uc.Documents.CancelDocumentSend(c.Request.Context(), appdocuments.SendQuote, id.String(), sendID)
	if err != nil {
		sendFail(c, err)
		return
	}
	data := toGenSend(*s)
	c.JSON(http.StatusOK, genquotes.QuoteSendResponse{Data: &data})
}

func (h *Handler) GetQuoteEmail(c *gin.Context, id genquotes.Id, params genquotes.GetQuoteEmailParams) {
	email := func() (*appdocuments.DocumentEmail, error) {
		return h.uc.Documents.DocumentEmail(c.Request.Context(), appdocuments.SendQuote, id.String())
	}
	if flag(params.Online) {
		email = func() (*appdocuments.DocumentEmail, error) {
			return h.uc.Documents.QuoteOnlineEmail(c.Request.Context(), id.String())
		}
	}
	e, err := email()
	if err != nil {
		sendFail(c, err)
		return
	}
	to := e.To
	if to == nil {
		to = []string{}
	}
	out := genquotes.DocumentEmail{To: to, Subject: e.Subject, Body: e.Body, Language: e.Language}
	if e.TemplateKey != "" {
		key := genquotes.DocumentEmailTemplateKey(e.TemplateKey)
		out.TemplateKey = &key
	}
	c.JSON(http.StatusOK, genquotes.DocumentEmailResponse{Data: &out})
}

func (h *Handler) BulkSendQuotes(c *gin.Context) {
	h.runBulk(c, func(in genquotes.QuoteBulkInput) ([]bulk.Outcome, error) {
		return h.uc.Bulk.Send(c.Request.Context(), in.Ids, flag(in.FinaliseDrafts), str(in.IdempotencyKey))
	})
}

func (h *Handler) BulkMarkQuotesSent(c *gin.Context) {
	h.runBulk(c, func(in genquotes.QuoteBulkInput) ([]bulk.Outcome, error) {
		return h.uc.Bulk.MarkSent(c.Request.Context(), in.Ids, flag(in.FinaliseDrafts), str(in.IdempotencyKey))
	})
}

func (h *Handler) BulkFinaliseQuotes(c *gin.Context) {
	h.runBulk(c, func(in genquotes.QuoteBulkInput) ([]bulk.Outcome, error) {
		return h.uc.Bulk.Finalise(c.Request.Context(), in.Ids)
	})
}

func (h *Handler) BulkDeleteQuotes(c *gin.Context) {
	h.runBulk(c, func(in genquotes.QuoteBulkInput) ([]bulk.Outcome, error) {
		return h.uc.Bulk.Delete(c.Request.Context(), in.Ids)
	})
}

func (h *Handler) BulkQuotePdfs(c *gin.Context) {
	var in genquotes.QuoteBulkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	f, outcomes, err := h.uc.Bulk.PDFs(c.Request.Context(), in.Ids)
	if err != nil {
		_ = mapError(c, err)
		return
	}
	if f == nil {
		_ = mapError(c, bulk.ErrNoPDF)
		return
	}
	var left []string
	for _, o := range outcomes {
		if !o.OK() {
			logInternal(o)
			left = append(left, o.ID)
		}
	}
	if len(left) > 0 {
		c.Header("X-Quotes-Left-Out", strings.Join(left, ","))
	}
	c.Header("Content-Disposition", contentdisposition.Format("attachment", f.Name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/zip", f.Data)
}

func (h *Handler) runBulk(c *gin.Context, run func(genquotes.QuoteBulkInput) ([]bulk.Outcome, error)) {
	var in genquotes.QuoteBulkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	outcomes, err := run(in)
	if err != nil {
		_ = mapError(c, err)
		return
	}
	data := make([]genquotes.QuoteBulkOutcome, len(outcomes))
	for i, o := range outcomes {
		logInternal(o)
		data[i] = genquotes.QuoteBulkOutcome{Id: o.ID, Ok: o.OK()}
		if code := o.Code(); code != "" {
			data[i].ErrorCode = &code
		}
	}
	c.JSON(http.StatusOK, genquotes.QuoteBulkResponse{Data: data})
}

// sendFail answers for what sending refused, else the quote's own errors.
func sendFail(c *gin.Context, err error) {
	if !dochttp.SendError(c, err) {
		_ = mapError(c, err)
	}
}

func toGenSend(s docsend.Send) genquotes.QuoteSend {
	out := genquotes.QuoteSend{Id: s.ID, Method: genquotes.QuoteSendMethod(s.Method), ScheduledFor: s.ScheduledFor, SentAt: s.SentAt,
		FailedAt: s.FailedAt, CancelledAt: s.CancelledAt, Waiting: s.Waiting(), State: genquotes.QuoteSendState(s.State(time.Now())),
		CreatedAt: s.CreatedAt, Online: &s.Online}
	if len(s.Recipients) > 0 {
		r := s.Recipients
		out.Recipients = &r
	}
	return out
}

// logInternal logs a quote a bulk action failed on without a reason the
// shop can act on.
func logInternal(o bulk.Outcome) {
	if o.Code() == "INTERNAL" {
		log.Printf("quotes bulk: quote %s: %v", o.ID, o.Err)
	}
}

func flag(b *bool) bool { return b != nil && *b }

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
