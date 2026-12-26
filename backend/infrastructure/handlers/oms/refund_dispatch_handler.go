package oms

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// RefundDispatchUC is appoms.RefundDispatcher's staff actions (#295,
// part 2): check a refund's route again, try again, match, undo "mark as
// paid", dismiss, send to the channel.
type RefundDispatchUC interface {
	CheckAgain(ctx context.Context, salesOrderID, refundID string) (*appoms.RefundCheck, error)
	TryAgain(ctx context.Context, in appoms.TryAgainInput) (*omsDomain.SalesOrderRefund, error)
	Match(ctx context.Context, in appoms.MatchInput) (*omsDomain.SalesOrderRefund, error)
	UndoPaid(ctx context.Context, in appoms.RefundNoteInput) (*omsDomain.SalesOrderRefund, error)
	Dismiss(ctx context.Context, in appoms.RefundNoteInput) (*omsDomain.SalesOrderRefund, error)
	Send(ctx context.Context, in appoms.SendRefundInput) (*omsDomain.SalesOrderRefund, error)
	StaffSendModes(r omsDomain.SalesOrderRefund) []omsDomain.RefundSendMode
}

var errRefundDispatchNotWired = errors.New("omsHandler: refund dispatch not wired (call WithRefundDispatch)")

// WithRefundDispatch wires the refund dispatch actions.
func (h *Handler) WithRefundDispatch(uc RefundDispatchUC) *Handler {
	h.refundDispatch = uc
	return h
}

func (h *Handler) respondRefund(c *gin.Context, refund *omsDomain.SalesOrderRefund, err error) {
	if err := mapError(c, err); err != nil {
		return
	}
	resp := h.toGenRefund(*refund)
	c.JSON(http.StatusOK, genoms.SalesOrderRefundResponse{Data: &resp})
}

// CheckSalesOrderRefund -- see appoms.RefundDispatcher.CheckAgain.
func (h *Handler) CheckSalesOrderRefund(c *gin.Context, id genoms.Id, refundID genoms.RefundId) {
	if h.refundDispatch == nil {
		_ = mapError(c, errRefundDispatchNotWired)
		return
	}
	check, err := h.refundDispatch.CheckAgain(c.Request.Context(), id, refundID)
	if err := mapError(c, err); err != nil {
		return
	}
	candidates := make([]genoms.SalesOrderRefundCandidate, len(check.Candidates))
	for i, cr := range check.Candidates {
		candidates[i] = genoms.SalesOrderRefundCandidate{Reference: cr.Reference, AmountMinorUnits: cr.AmountMinorUnits,
			CurrencyCode: cr.CurrencyCode, Status: genoms.SalesOrderRefundCandidateStatus(cr.Status)}
	}
	resp := genoms.SalesOrderRefundCheck{Refund: h.toGenRefund(check.Refund), Candidates: candidates}
	c.JSON(http.StatusOK, genoms.SalesOrderRefundCheckResponse{Data: &resp})
}

// TryAgainSalesOrderRefund -- see appoms.RefundDispatcher.TryAgain.
func (h *Handler) TryAgainSalesOrderRefund(c *gin.Context, id genoms.Id, refundID genoms.RefundId) {
	if h.refundDispatch == nil {
		_ = mapError(c, errRefundDispatchNotWired)
		return
	}
	var req genoms.TryAgainSalesOrderRefundRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
			return
		}
	}
	in := appoms.TryAgainInput{SalesOrderID: id, RefundID: refundID}
	if req.ConfirmDifferent != nil {
		in.ConfirmDifferent = *req.ConfirmDifferent
	}
	refund, err := h.refundDispatch.TryAgain(c.Request.Context(), in)
	h.respondRefund(c, refund, err)
}

// MatchSalesOrderRefund -- see appoms.RefundDispatcher.Match.
func (h *Handler) MatchSalesOrderRefund(c *gin.Context, id genoms.Id, refundID genoms.RefundId) {
	if h.refundDispatch == nil {
		_ = mapError(c, errRefundDispatchNotWired)
		return
	}
	var req genoms.MatchSalesOrderRefundRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Reference == "" || len(req.Reference) > omsDomain.MaxRefundReferenceLength {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "reference is required, at most 200 characters")
		return
	}
	in := appoms.MatchInput{SalesOrderID: id, RefundID: refundID, Reference: req.Reference}
	if req.AcceptAmountDifference != nil {
		in.AcceptAmountDifference = *req.AcceptAmountDifference
	}
	refund, err := h.refundDispatch.Match(c.Request.Context(), in)
	h.respondRefund(c, refund, err)
}

// SendSalesOrderRefund -- see appoms.RefundDispatcher.Send.
func (h *Handler) SendSalesOrderRefund(c *gin.Context, id genoms.Id, refundID genoms.RefundId) {
	if h.refundDispatch == nil {
		_ = mapError(c, errRefundDispatchNotWired)
		return
	}
	var req genoms.SendSalesOrderRefundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = mapError(c, omsDomain.ErrRefundSendModeUnknown)
		return
	}
	refund, err := h.refundDispatch.Send(c.Request.Context(), appoms.SendRefundInput{
		SalesOrderID: id, RefundID: refundID, Mode: omsDomain.RefundSendMode(req.Mode),
	})
	h.respondRefund(c, refund, err)
}

// UndoSalesOrderRefundPaid -- see appoms.RefundDispatcher.UndoPaid.
func (h *Handler) UndoSalesOrderRefundPaid(c *gin.Context, id genoms.Id, refundID genoms.RefundId) {
	h.refundNote(c, id, refundID, func(ctx context.Context, in appoms.RefundNoteInput) (*omsDomain.SalesOrderRefund, error) {
		return h.refundDispatch.UndoPaid(ctx, in)
	})
}

// DismissSalesOrderRefund -- see appoms.RefundDispatcher.Dismiss.
func (h *Handler) DismissSalesOrderRefund(c *gin.Context, id genoms.Id, refundID genoms.RefundId) {
	h.refundNote(c, id, refundID, func(ctx context.Context, in appoms.RefundNoteInput) (*omsDomain.SalesOrderRefund, error) {
		return h.refundDispatch.Dismiss(ctx, in)
	})
}

func (h *Handler) refundNote(c *gin.Context, id, refundID string, act func(context.Context, appoms.RefundNoteInput) (*omsDomain.SalesOrderRefund, error)) {
	if h.refundDispatch == nil {
		_ = mapError(c, errRefundDispatchNotWired)
		return
	}
	var req genoms.SalesOrderRefundNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = mapError(c, omsDomain.ErrRefundNoteRequired)
		return
	}
	refund, err := act(c.Request.Context(), appoms.RefundNoteInput{SalesOrderID: id, RefundID: refundID, Note: req.Note})
	h.respondRefund(c, refund, err)
}
