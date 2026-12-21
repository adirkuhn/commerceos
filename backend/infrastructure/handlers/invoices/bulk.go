package invoices

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/application/invoicebulk"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) BulkSendInvoices(c *gin.Context) {
	h.runBulk(c, func(in geninvoices.InvoiceBulkInput) ([]invoices.BulkOutcome, error) {
		return h.bulk.Send(c.Request.Context(), in.Ids, invoicebulk.SendInput{AttachUBL: flag(in.AttachUbl), IssueDrafts: flag(in.IssueDrafts),
			Key: deref(in.IdempotencyKey)})
	})
}

func (h *Handler) BulkMarkInvoicesSent(c *gin.Context) {
	h.runBulk(c, func(in geninvoices.InvoiceBulkInput) ([]invoices.BulkOutcome, error) {
		return h.bulk.MarkSent(c.Request.Context(), in.Ids, flag(in.IssueDrafts), deref(in.IdempotencyKey))
	})
}

func (h *Handler) BulkPayInvoices(c *gin.Context) {
	h.runBulk(c, func(in geninvoices.InvoiceBulkInput) ([]invoices.BulkOutcome, error) {
		return h.bulk.Pay(c.Request.Context(), in.Ids)
	})
}

func (h *Handler) BulkDeleteInvoices(c *gin.Context) {
	h.runBulk(c, func(in geninvoices.InvoiceBulkInput) ([]invoices.BulkOutcome, error) {
		return h.bulk.Delete(c.Request.Context(), in.Ids)
	})
}

func (h *Handler) BulkInvoicePdfs(c *gin.Context) {
	var in geninvoices.InvoiceBulkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	f, outcomes, err := h.bulk.PDFs(c.Request.Context(), in.Ids)
	if err != nil {
		fail(c, err)
		return
	}
	if f == nil {
		fail(c, invoices.ErrBulkNoPDF)
		return
	}
	var left []string
	for _, o := range outcomes {
		if !o.OK() {
			logInternal(o)
			left = append(left, o.InvoiceID)
		}
	}
	if len(left) > 0 {
		c.Header("X-Invoices-Left-Out", strings.Join(left, ","))
	}
	c.Header("Content-Disposition", contentdisposition.Format("attachment", f.Name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/zip", f.Data)
}

func (h *Handler) runBulk(c *gin.Context, run func(geninvoices.InvoiceBulkInput) ([]invoices.BulkOutcome, error)) {
	var in geninvoices.InvoiceBulkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	outcomes, err := run(in)
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]geninvoices.InvoiceBulkOutcome, len(outcomes))
	for i, o := range outcomes {
		logInternal(o)
		data[i] = geninvoices.InvoiceBulkOutcome{Id: o.InvoiceID, Ok: o.OK()}
		if code := o.Code(); code != "" {
			data[i].ErrorCode = &code
		}
		if r := o.Reason(); r != "" {
			reason := geninvoices.InvoiceBulkOutcomeReason(r)
			data[i].Reason = &reason
		}
	}
	c.JSON(http.StatusOK, geninvoices.InvoiceBulkResponse{Data: data})
}

// logInternal logs an invoice a bulk action failed on without a reason
// the shop can act on.
func logInternal(o invoices.BulkOutcome) {
	if o.Code() == "INTERNAL" {
		log.Printf("invoices bulk: invoice %s: %v", o.InvoiceID, o.Err)
	}
}

func flag(b *bool) bool { return b != nil && *b }
