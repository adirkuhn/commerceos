package oms

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// RefundsUC is appoms.SalesOrderRefundsUseCase: an order's refunds, what
// orders still owe back, and marking a refund paid.
type RefundsUC interface {
	List(ctx context.Context, salesOrderID string) (omsDomain.SalesOrderRefunds, error)
	Get(ctx context.Context, refundID string) (*omsDomain.SalesOrderRefund, error)
	OpenMinorUnits(ctx context.Context, salesOrderIDs []string) (map[string]int64, error)
	MarkPaid(ctx context.Context, in appoms.MarkRefundPaidInput) (*omsDomain.SalesOrderRefund, error)
}

var errRefundsNotWired = errors.New("omsHandler: refunds use case not wired (call WithRefunds)")

// WithRefunds wires the order refunds (#295): their routes, the refunds
// on an order's detail and open_refund_minor_units on every order.
func (h *Handler) WithRefunds(uc RefundsUC) *Handler {
	h.refunds = uc
	return h
}

// ListSalesOrderRefunds -- see appoms.SalesOrderRefundsUseCase.List.
func (h *Handler) ListSalesOrderRefunds(c *gin.Context, id genoms.Id) {
	if h.refunds == nil {
		_ = mapError(c, errRefundsNotWired)
		return
	}
	refunds, err := h.refunds.List(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := genoms.SalesOrderRefundList{Refunds: h.toGenRefunds(refunds)}
	c.JSON(http.StatusOK, genoms.SalesOrderRefundListResponse{Data: &resp})
}

// GetSalesOrderRefund -- see appoms.SalesOrderRefundsUseCase.Get.
func (h *Handler) GetSalesOrderRefund(c *gin.Context, refundID string) {
	if h.refunds == nil {
		_ = mapError(c, errRefundsNotWired)
		return
	}
	refund, err := h.refunds.Get(c.Request.Context(), refundID)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := h.toGenRefund(*refund)
	c.JSON(http.StatusOK, genoms.SalesOrderRefundResponse{Data: &resp})
}

// MarkSalesOrderRefundPaid -- see appoms.SalesOrderRefundsUseCase.MarkPaid.
func (h *Handler) MarkSalesOrderRefundPaid(c *gin.Context, id genoms.Id, refundID string) {
	if h.refunds == nil {
		_ = mapError(c, errRefundsNotWired)
		return
	}
	var req genoms.MarkSalesOrderRefundPaidRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if req.PaidOn.IsZero() {
		_ = mapError(c, omsDomain.ErrRefundPaidOnRequired)
		return
	}
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	payment := omsDomain.RefundPayment{PaidOn: req.PaidOn.Time}
	if req.Reference != nil {
		payment.Reference = *req.Reference
	}
	refund, err := h.refunds.MarkPaid(c.Request.Context(), appoms.MarkRefundPaidInput{
		SalesOrderID: id, RefundID: refundID, Payment: payment, UserID: userID,
	})
	if err := mapError(c, err); err != nil {
		return
	}
	resp := h.toGenRefund(*refund)
	c.JSON(http.StatusOK, genoms.SalesOrderRefundResponse{Data: &resp})
}

// openRefunds is what each order still owes back; none when refunds are
// not wired.
func (h *Handler) openRefunds(c *gin.Context, ids []string) (map[string]int64, bool) {
	if h.refunds == nil {
		return map[string]int64{}, true
	}
	open, err := h.refunds.OpenMinorUnits(c.Request.Context(), ids)
	if err := mapError(c, err); err != nil {
		return nil, false
	}
	return open, true
}

// detailRefunds is an order's refunds for its detail; empty when refunds
// are not wired.
func (h *Handler) detailRefunds(c *gin.Context, id string) ([]genoms.SalesOrderRefund, bool) {
	if h.refunds == nil {
		return []genoms.SalesOrderRefund{}, true
	}
	refunds, err := h.refunds.List(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return nil, false
	}
	return h.toGenRefunds(refunds), true
}

func (h *Handler) toGenRefunds(refunds omsDomain.SalesOrderRefunds) []genoms.SalesOrderRefund {
	out := make([]genoms.SalesOrderRefund, len(refunds))
	for i, r := range refunds {
		out[i] = h.toGenRefund(r)
	}
	return out
}

// toGenRefund is the refund with the modes staff may send it with now
// (none when the refund dispatch is not wired).
func (h *Handler) toGenRefund(r omsDomain.SalesOrderRefund) genoms.SalesOrderRefund {
	out := toGenSalesOrderRefund(r)
	if h.refundDispatch == nil {
		return out
	}
	for _, m := range h.refundDispatch.StaffSendModes(r) {
		out.SendModes = append(out.SendModes, genoms.SalesOrderRefundSendMode(m))
	}
	return out
}

func toGenSalesOrderRefund(r omsDomain.SalesOrderRefund) genoms.SalesOrderRefund {
	out := genoms.SalesOrderRefund{
		Id: r.ID, SalesOrderId: r.SalesOrderID, LineItemId: r.LineItemID, ItemName: r.ItemName,
		Quantity: r.Quantity, AmountMinorUnits: r.AmountMinorUnits, GoodsMinorUnits: r.Goods(), CurrencyCode: r.CurrencyCode,
		State: genoms.SalesOrderRefundState(r.State), Reason: r.Reason, Reference: r.Reference,
		InvoiceId: r.InvoiceID, CreditNoteId: r.CreditNoteID, InvoicePaymentId: r.InvoicePaymentID, CreatedAt: r.CreatedAt,
		AfterInvoiceIssued: r.AfterInvoiceIssued, CreditNoteDue: r.CreditNoteDue(),
		DispatchState: genoms.SalesOrderRefundDispatchState(r.Dispatch()), Route: r.Route, Attempts: r.Attempts,
		LastAttemptAt: r.LastAttemptAt, LastError: r.LastError, CheckOutcome: genoms.SalesOrderRefundCheckOutcome(r.CheckOutcome),
		ChannelRefundReference: r.ChannelRefundReference, ChannelAmountMinorUnits: r.ChannelAmountMinorUnits,
		DispatchNote: r.DispatchNote, CanTryAgain: r.CanTryAgain(),
		// Held to be read again (refund_recheck.go) is not being sent.
		BeingSent:    r.InFlight(time.Now()) && !r.RecheckPending(),
		SendModes:    []genoms.SalesOrderRefundSendMode{},
		RecheckDueAt: r.RecheckDueAt, RecheckedAt: r.RecheckedAt,
	}
	if r.SendMode != "" {
		mode := genoms.SalesOrderRefundSendMode(r.SendMode)
		out.SendMode = &mode
	}
	if r.PaidOn != nil {
		out.PaidOn = &openapi_types.Date{Time: *r.PaidOn}
	}
	return out
}
