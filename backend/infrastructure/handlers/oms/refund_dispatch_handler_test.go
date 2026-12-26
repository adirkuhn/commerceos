package oms_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubRefundDispatch struct {
	err      error
	gotTry   appoms.TryAgainInput
	gotMatch appoms.MatchInput
	gotNote  appoms.RefundNoteInput
	gotSend  appoms.SendRefundInput
	called   string
	modes    []omsDomain.RefundSendMode
	// shape changes the refund each call returns.
	shape func(*omsDomain.SalesOrderRefund)
}

func (s *stubRefundDispatch) Send(_ context.Context, in appoms.SendRefundInput) (*omsDomain.SalesOrderRefund, error) {
	s.called, s.gotSend = "send", in
	r, err := s.refund(in.RefundID, omsDomain.DispatchPending)
	if err != nil {
		return nil, err
	}
	r.SendMode = in.Mode
	return r, nil
}

func (s *stubRefundDispatch) StaffSendModes(omsDomain.SalesOrderRefund) []omsDomain.RefundSendMode {
	return s.modes
}

func (s *stubRefundDispatch) refund(id string, state omsDomain.DispatchState) (*omsDomain.SalesOrderRefund, error) {
	if s.err != nil {
		return nil, s.err
	}
	refundState := omsDomain.RefundStateOpen
	if state.IsPaid() {
		refundState = omsDomain.RefundStatePaid
	}
	r := &omsDomain.SalesOrderRefund{ID: id, SalesOrderID: "so-1", ItemName: "Product B", Quantity: 1, AmountMinorUnits: 545,
		CurrencyCode: "EUR", State: refundState, Route: "stripe", DispatchState: state, Attempts: 1,
		LastError: "stripe: timeout"}
	if s.shape != nil {
		s.shape(r)
	}
	return r, nil
}

func (s *stubRefundDispatch) CheckAgain(_ context.Context, _, refundID string) (*appoms.RefundCheck, error) {
	s.called = "check"
	r, err := s.refund(refundID, omsDomain.DispatchCheckByHand)
	if err != nil {
		return nil, err
	}
	r.CheckOutcome = omsDomain.CheckCandidate
	return &appoms.RefundCheck{Refund: *r, Candidates: []omsDomain.ChannelRefund{{Reference: "re_admin", AmountMinorUnits: 545,
		CurrencyCode: "EUR", Status: omsDomain.ChannelRefundPaid}}}, nil
}

func (s *stubRefundDispatch) TryAgain(_ context.Context, in appoms.TryAgainInput) (*omsDomain.SalesOrderRefund, error) {
	s.called, s.gotTry = "try", in
	return s.refund(in.RefundID, omsDomain.DispatchPending)
}

func (s *stubRefundDispatch) Match(_ context.Context, in appoms.MatchInput) (*omsDomain.SalesOrderRefund, error) {
	s.called, s.gotMatch = "match", in
	return s.refund(in.RefundID, omsDomain.DispatchPaidAutomatically)
}

func (s *stubRefundDispatch) UndoPaid(_ context.Context, in appoms.RefundNoteInput) (*omsDomain.SalesOrderRefund, error) {
	s.called, s.gotNote = "undo", in
	return s.refund(in.RefundID, omsDomain.DispatchCheckByHand)
}

func (s *stubRefundDispatch) Dismiss(_ context.Context, in appoms.RefundNoteInput) (*omsDomain.SalesOrderRefund, error) {
	s.called, s.gotNote = "dismiss", in
	return s.refund(in.RefundID, omsDomain.DispatchNotNeeded)
}

func dispatchRouter(uc *stubRefundDispatch) *gin.Engine {
	h := refundsHandler(&stubListSalesOrders{}, &stubGetSalesOrder{}, &stubRefunds{})
	if uc != nil {
		h = h.WithRefundDispatch(uc)
	}
	return routerFor(middleware.RoleCustomerUser, h)
}

const refundPath = "/api/v1/sales-orders/so-1/refunds/r-1/"

func TestCheckSalesOrderRefund_returnsTheRefundAndItsCandidates(t *testing.T) {
	uc := &stubRefundDispatch{}
	w := doRequest(dispatchRouter(uc), "POST", refundPath+"check", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genoms.SalesOrderRefundCheckResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	assert.Equal(t, genoms.SalesOrderRefundCheckOutcomeCandidate, resp.Data.Refund.CheckOutcome)
	require.Len(t, resp.Data.Candidates, 1)
	assert.Equal(t, "re_admin", resp.Data.Candidates[0].Reference)
	assert.Equal(t, "stripe: timeout", resp.Data.Refund.LastError)
	assert.Equal(t, 1, resp.Data.Refund.Attempts)
}

func TestTryAgainSalesOrderRefund_withAndWithoutABody(t *testing.T) {
	uc := &stubRefundDispatch{}
	w := doRequest(dispatchRouter(uc), "POST", refundPath+"try-again", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appoms.TryAgainInput{SalesOrderID: "so-1", RefundID: "r-1"}, uc.gotTry)

	w = doRequest(dispatchRouter(uc), "POST", refundPath+"try-again", map[string]any{"confirm_different": []string{"re_admin"}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"re_admin"}, uc.gotTry.ConfirmDifferent)
	assert.Contains(t, w.Body.String(), `"dispatch_state":"pending"`)

	w = doRequest(dispatchRouter(uc), "POST", refundPath+"try-again", "nope")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestMatchSalesOrderRefund(t *testing.T) {
	uc := &stubRefundDispatch{}
	w := doRequest(dispatchRouter(uc), "POST", refundPath+"match", map[string]any{"reference": "re_admin", "accept_amount_difference": true})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appoms.MatchInput{SalesOrderID: "so-1", RefundID: "r-1", Reference: "re_admin", AcceptAmountDifference: true}, uc.gotMatch)
	assert.Contains(t, w.Body.String(), `"dispatch_state":"paid_automatically"`)

	for name, body := range map[string]any{"none": map[string]any{}, "not json": "nope"} {
		uc := &stubRefundDispatch{}
		w := doRequest(dispatchRouter(uc), "POST", refundPath+"match", body)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, name)
		assert.Empty(t, uc.called, name)
	}
}

func TestUndoAndDismissSalesOrderRefund_passTheReason(t *testing.T) {
	for action, called := range map[string]string{"undo-paid": "undo", "dismiss": "dismiss"} {
		uc := &stubRefundDispatch{}
		w := doRequest(dispatchRouter(uc), "POST", refundPath+action, map[string]any{"note": "clicked by mistake"})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, called, uc.called)
		assert.Equal(t, appoms.RefundNoteInput{SalesOrderID: "so-1", RefundID: "r-1", Note: "clicked by mistake"}, uc.gotNote)

		w = doRequest(dispatchRouter(&stubRefundDispatch{}), "POST", refundPath+action, "nope")
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, action)
		assert.Contains(t, w.Body.String(), "SALES_ORDER_REFUND_NOTE_REQUIRED")
	}
}

func TestRefundDispatchRoutes_mapErrors(t *testing.T) {
	cases := map[error]int{
		omsDomain.ErrSalesOrderRefundNotFound:                      http.StatusNotFound,
		omsDomain.ErrRefundMatchNotFound:                           http.StatusNotFound,
		omsDomain.ErrRefundNotRetryable:                            http.StatusConflict,
		omsDomain.ErrRefundBeingSent:                               http.StatusConflict,
		omsDomain.ErrRefundReferenceLinked:                         http.StatusConflict,
		omsDomain.ErrRefundNotDismissable:                          http.StatusConflict,
		omsDomain.ErrRefundUndoPaymentLinked:                       http.StatusConflict,
		omsDomain.ErrRefundMatchAmountDiffers:                      http.StatusUnprocessableEntity,
		omsDomain.ErrRefundMatchNotPaid:                            http.StatusUnprocessableEntity,
		omsDomain.ErrRefundNoteRequired:                            http.StatusUnprocessableEntity,
		omsDomain.ErrRefundNoteTooLong:                             http.StatusUnprocessableEntity,
		omsDomain.ErrRefundNotSendable:                             http.StatusConflict,
		omsDomain.ErrRefundSendModeUnknown:                         http.StatusUnprocessableEntity,
		omsDomain.ErrRefundSendUnsupported:                         http.StatusUnprocessableEntity,
		omsDomain.ErrSalesOrderNotFound:                            http.StatusNotFound,
		fmt.Errorf("x: %w", omsDomain.ErrRefundChannelUnreachable): http.StatusBadGateway,
	}
	for err, code := range cases {
		for action, body := range map[string]any{"check": nil, "try-again": nil, "match": map[string]any{"reference": "re_1"},
			"undo-paid": map[string]any{"note": "x"}, "dismiss": map[string]any{"note": "x"}, "send": map[string]any{"mode": "gateway"}} {
			w := doRequest(dispatchRouter(&stubRefundDispatch{err: err}), "POST", refundPath+action, body)
			assert.Equal(t, code, w.Code, "%s %v", action, err)
		}
	}
}

func TestRefundDispatchRoutes_notWiredIsAServerError(t *testing.T) {
	w := doRequest(dispatchRouter(nil), "POST", refundPath+"check", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestSendSalesOrderRefund_passesTheModeAndReturnsTheRefundPending(t *testing.T) {
	for _, mode := range []string{"gateway", "record"} {
		uc := &stubRefundDispatch{}
		w := doRequest(dispatchRouter(uc), "POST", refundPath+"send", map[string]any{"mode": mode})

		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, appoms.SendRefundInput{SalesOrderID: "so-1", RefundID: "r-1", Mode: omsDomain.RefundSendMode(mode)}, uc.gotSend)
		var resp genoms.SalesOrderRefundResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.NotNil(t, resp.Data)
		assert.Equal(t, genoms.SalesOrderRefundDispatchStatePending, resp.Data.DispatchState)
		require.NotNil(t, resp.Data.SendMode)
		assert.Equal(t, genoms.SalesOrderRefundSendMode(mode), *resp.Data.SendMode)
	}
}

func TestSendSalesOrderRefund_aBodyWithoutAModeIsRefused(t *testing.T) {
	for name, body := range map[string]any{"none": nil, "not json": "nope"} {
		uc := &stubRefundDispatch{}
		w := doRequest(dispatchRouter(uc), "POST", refundPath+"send", body)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, name)
		assert.Contains(t, w.Body.String(), "SALES_ORDER_REFUND_SEND_MODE_UNKNOWN", name)
		assert.Empty(t, uc.called, name)
	}
}

// Every refund shown says which modes staff may send it with now.
func TestRefunds_sayWhichSendModesAreOffered(t *testing.T) {
	uc := &stubRefundDispatch{modes: []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway, omsDomain.RefundSendRecordOnly}}
	w := doRequest(dispatchRouter(uc), "POST", refundPath+"try-again", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"send_modes":["gateway","record"]`)

	w = doRequest(dispatchRouter(&stubRefundDispatch{}), "POST", refundPath+"try-again", nil)
	assert.Contains(t, w.Body.String(), `"send_modes":[]`, "none offered: an empty list")
}

// A refund paid automatically says when it is read again in its route,
// and once it was; held for that read it is not "being sent".
func TestRefunds_sayWhenTheyAreReadAgain(t *testing.T) {
	due := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	held := time.Now().Add(5 * time.Minute)
	uc := &stubRefundDispatch{shape: func(r *omsDomain.SalesOrderRefund) {
		r.RecheckDueAt, r.ClaimToken, r.ClaimedUntil = &due, "w1", &held
	}}
	w := doRequest(dispatchRouter(uc), "POST", refundPath+"match", map[string]any{"reference": "re_admin"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genoms.SalesOrderRefundResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	require.NotNil(t, resp.Data.RecheckDueAt)
	assert.True(t, due.Equal(*resp.Data.RecheckDueAt))
	assert.Nil(t, resp.Data.RecheckedAt)
	assert.False(t, resp.Data.BeingSent, "being read again is not being sent")

	checked := due.Add(time.Minute)
	uc = &stubRefundDispatch{shape: func(r *omsDomain.SalesOrderRefund) {
		r.CheckOutcome, r.RecheckDueAt, r.RecheckedAt = omsDomain.CheckDisappeared, &due, &checked
	}}
	w = doRequest(dispatchRouter(uc), "POST", refundPath+"try-again", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"check_outcome":"disappeared"`)
	assert.Contains(t, w.Body.String(), `"rechecked_at":"2026-12-28T09:01:00Z"`)
}
