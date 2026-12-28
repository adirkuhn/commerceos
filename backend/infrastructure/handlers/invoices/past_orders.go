package invoices

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// pastOrderInvoicer invoices past paid orders in bulk (#326).
type pastOrderInvoicer interface {
	PreviewPastOrders(ctx context.Context, f invoices.PastOrderFilter) (appinvoices.PastOrdersPreview, error)
	InvoicePastOrders(ctx context.Context, orderIDs []string, includeFiled bool) ([]appinvoices.PastOrderOutcome, error)
}

var errPastOrdersNotWired = errors.New("invoicesHandler: past orders not wired")

// PreviewInvoicePastOrders -- POST /invoices/from-orders/preview.
func (h *Handler) PreviewInvoicePastOrders(c *gin.Context) {
	if h.pastOrders == nil {
		fail(c, errPastOrdersNotWired)
		return
	}
	var in geninvoices.PastOrdersFilter
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	p, err := h.pastOrders.PreviewPastOrders(c.Request.Context(), invoices.PastOrderFilter{From: in.From.Time, To: in.To.Time,
		Sources: list(in.Sources), PaymentMethods: list(in.PaymentMethods)})
	if err != nil {
		fail(c, err)
		return
	}
	data := geninvoices.PastOrdersPreview{More: p.More, Orders: make([]geninvoices.PastOrderCheck, len(p.Orders))}
	for i, o := range p.Orders {
		data.Orders[i] = geninvoices.PastOrderCheck{SalesOrderId: o.SalesOrderID, Number: o.Number, Source: o.Source,
			PaymentMethod: o.PaymentMethod, Currency: o.Currency, OccurredAt: o.OccurredAt, TotalMinorUnits: o.TotalMinorUnits,
			Ready: o.Err == nil, ErrorCode: errorCode(o.Err)}
	}
	c.JSON(http.StatusOK, geninvoices.PastOrdersPreviewResponse{Data: data})
}

// InvoicePastOrders -- POST /invoices/from-orders.
func (h *Handler) InvoicePastOrders(c *gin.Context) {
	if h.pastOrders == nil {
		fail(c, errPastOrdersNotWired)
		return
	}
	var in geninvoices.InvoicePastOrdersInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	outcomes, err := h.pastOrders.InvoicePastOrders(c.Request.Context(), in.SalesOrderIds, flag(in.IncludeFiledPeriods))
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]geninvoices.PastOrderOutcome, len(outcomes))
	for i, o := range outcomes {
		data[i] = geninvoices.PastOrderOutcome{SalesOrderId: o.SalesOrderID, Ok: o.Err == nil, ErrorCode: errorCode(o.Err)}
		if o.InvoiceID != "" {
			id := o.InvoiceID
			data[i].InvoiceId = &id
		}
		if o.Err != nil && *data[i].ErrorCode == "INTERNAL" {
			log.Printf("invoices from past orders: order %s: %v", o.SalesOrderID, o.Err)
		}
	}
	c.JSON(http.StatusOK, geninvoices.InvoicePastOrdersResponse{Data: data})
}

// errorCode is err's code for the shop; nil when there is no error.
func errorCode(err error) *string {
	if err == nil {
		return nil
	}
	code := "INTERNAL"
	if c, _, ok := errs.CodeOf(err); ok {
		code = c
	}
	return &code
}

func list(s *[]string) []string {
	if s == nil {
		return nil
	}
	return *s
}
