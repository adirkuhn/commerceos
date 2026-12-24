package deliveries

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// maxPayoutForm bounds a proof-of-payment upload request (one file of at
// most MaxPayoutFileBytes plus the form around it).
const maxPayoutForm = deliveriesDomain.MaxPayoutFileBytes + 1<<20

func (h *Handler) GetCourierStatement(c *gin.Context, id openapi_types.UUID, params gendeliveries.GetCourierStatementParams) {
	if params.To.Before(params.From.Time) {
		middleware.Fail(c, http.StatusBadRequest, "INVALID_PERIOD", "to is before from")
		return
	}
	s, err := h.uc.Payouts.Statement(c.Request.Context(), id.String(), params.From.Time, params.To.Time)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.CourierStatementResponse{Data: toGenStatement(s)})
}

func (h *Handler) ListCourierPayouts(c *gin.Context, id openapi_types.UUID, params gendeliveries.ListCourierPayoutsParams) {
	page, perPage := 1, appdeliveries.DefaultPayoutsPerPage
	if params.Page != nil {
		page = *params.Page
	}
	if params.PerPage != nil {
		perPage = *params.PerPage
	}
	list, err := h.uc.Payouts.List(c.Request.Context(), id.String(), page, perPage)
	if mapError(c, err) != nil {
		return
	}
	out := make([]gendeliveries.Payout, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, toGenPayout(&list.Items[i]))
	}
	c.JSON(http.StatusOK, gendeliveries.PayoutListResponse{
		Data: out, Meta: gendeliveries.PageMeta{Total: list.Total, Page: max(page, 1), PerPage: min(perPage, appdeliveries.MaxPayoutsPerPage)},
	})
}

func (h *Handler) CreateCourierPayout(c *gin.Context) {
	var req gendeliveries.CreatePayoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appdeliveries.CreatePayoutInput{
		CourierID: req.CourierId.String(), From: req.From.Time, To: req.To.Time, SalesOrderIDs: uuidStrings(req.SalesOrderIds),
	}
	if req.Note != nil {
		in.Note = *req.Note
	}
	p, err := h.uc.Payouts.Create(c.Request.Context(), in)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusCreated, gendeliveries.PayoutResponse{Data: toGenPayout(p)})
}

func (h *Handler) MarkPayoutPaid(c *gin.Context, id openapi_types.UUID) {
	var req gendeliveries.MarkPayoutPaidRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := deliveriesDomain.MarkPaidInput{PaidOn: req.PaidOn.Time, Note: req.Note}
	if req.InvoiceReference != nil {
		in.InvoiceReference = *req.InvoiceReference
	}
	p, err := h.uc.Payouts.MarkPaid(c.Request.Context(), id.String(), in)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.PayoutResponse{Data: toGenPayout(p)})
}

func (h *Handler) GetPayout(c *gin.Context, id openapi_types.UUID) {
	p, err := h.uc.Payouts.Get(c.Request.Context(), id.String())
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.PayoutResponse{Data: toGenPayout(p)})
}

func (h *Handler) VoidPayout(c *gin.Context, id openapi_types.UUID) {
	p, err := h.uc.Payouts.Void(c.Request.Context(), id.String())
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.PayoutResponse{Data: toGenPayout(p)})
}

func (h *Handler) AddPayoutFile(c *gin.Context, id openapi_types.UUID) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPayoutForm)
	fh, err := c.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", deliveriesDomain.ErrPayoutFileTooBig)
			return
		}
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "send one file")
		return
	}
	if fh.Size > deliveriesDomain.MaxPayoutFileBytes {
		middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", deliveriesDomain.ErrPayoutFileTooBig)
		return
	}
	f, err := fh.Open()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, deliveriesDomain.MaxPayoutFileBytes+1))
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	file, err := h.uc.PayoutFiles.AddFile(c.Request.Context(), id.String(), appdeliveries.FileUpload{Name: fh.Filename, Data: data})
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusCreated, gendeliveries.PayoutFileResponse{Data: toGenPayoutFile(*file)})
}

// GetPayoutFile sends a proof of payment: a PDF or picture inline (the
// only types it may be kept as), everything but a PDF sandboxed.
func (h *Handler) GetPayoutFile(c *gin.Context, id openapi_types.UUID, fileID openapi_types.UUID) {
	f, err := h.uc.PayoutFiles.OpenFile(c.Request.Context(), id.String(), fileID.String())
	if mapError(c, err) != nil {
		return
	}
	kind, disposition := "application/octet-stream", "attachment"
	switch f.ContentType {
	case "application/pdf", "image/jpeg", "image/png", "image/webp":
		kind, disposition = f.ContentType, "inline"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	if kind != "application/pdf" {
		c.Header("Content-Security-Policy", "sandbox")
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", contentdisposition.Format(disposition, f.Name))
	c.Data(http.StatusOK, kind, f.Data)
}

func (h *Handler) RemovePayoutFile(c *gin.Context, id openapi_types.UUID, fileID openapi_types.UUID) {
	if mapError(c, h.uc.PayoutFiles.RemoveFile(c.Request.Context(), id.String(), fileID.String())) != nil {
		return
	}
	c.Status(http.StatusNoContent)
}
