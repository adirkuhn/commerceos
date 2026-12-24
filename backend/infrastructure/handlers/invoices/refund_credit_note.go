package invoices

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// refundCreditMaker makes the credit note of a sales order's refund the
// issued invoice still charges (appinvoices.Service.MakeRefundCreditNote).
type refundCreditMaker interface {
	MakeRefundCreditNote(ctx context.Context, refundID string) (*invoices.Invoice, error)
}

var errRefundCreditsNotWired = errors.New("invoicesHandler: refund credit notes not wired")

// MakeRefundCreditNote -- POST /sales-order-refunds/{refundId}/credit-note.
func (h *Handler) MakeRefundCreditNote(c *gin.Context, refundID string) {
	if h.refundCredits == nil {
		fail(c, errRefundCreditsNotWired)
		return
	}
	note, err := h.refundCredits.MakeRefundCreditNote(c.Request.Context(), refundID)
	h.respond(c, http.StatusCreated, note, err)
}

// creditedRefunds are, on a credit note, the refunds it credits.
func creditedRefunds(rs []invoices.CreditedRefund) *[]geninvoices.CreditedRefund {
	out := make([]geninvoices.CreditedRefund, len(rs))
	for i, r := range rs {
		out[i] = geninvoices.CreditedRefund{Id: r.ID, SalesOrderId: r.SalesOrderID, OrderNumber: r.OrderNumber, ItemName: r.ItemName,
			Quantity: r.Quantity, AmountMinor: r.AmountMinor, Currency: r.Currency, InvoicePaymentId: r.InvoicePaymentID}
		if r.PaidOn != nil {
			out[i].PaidOn = &openapi_types.Date{Time: *r.PaidOn}
		}
	}
	return &out
}
