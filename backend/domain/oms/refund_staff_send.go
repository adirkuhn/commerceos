package oms

import (
	"slices"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Staff sending a refund that waits by hand to its channel themselves
// (WooCommerce): through the gateway, or only recorded there while staff
// pay the customer. It is staff's choice for that one refund, over the
// payment method's setting and its order age limit. The refund is only
// made pending with the mode chosen: the refund_dispatch job sends it,
// reading the channel's refunds first, so one the channel has already --
// ours, or one made there that could be it -- is matched or checked by
// hand, never paid twice.

// RefundSendMode is how staff chose to send a refund (SalesOrderRefund.SendMode).
type RefundSendMode string

const (
	// RefundSendThroughGateway: the channel asks the gateway the customer
	// paid with to pay the money back (WooCommerce api_refund).
	RefundSendThroughGateway RefundSendMode = "gateway"
	// RefundSendRecordOnly: the channel only records the refund; staff pay
	// the customer themselves, then mark it paid.
	RefundSendRecordOnly RefundSendMode = "record"
)

// RefundSendModes lists every mode.
func RefundSendModes() []RefundSendMode {
	return []RefundSendMode{RefundSendThroughGateway, RefundSendRecordOnly}
}

// Valid: one of RefundSendModes.
func (m RefundSendMode) Valid() bool { return slices.Contains(RefundSendModes(), m) }

// Decision is the send decision staff's choice stands for: always sent,
// recorded only for RefundSendRecordOnly.
func (m RefundSendMode) Decision() RefundSendDecision {
	return RefundSendDecision{Send: true, RecordOnly: m == RefundSendRecordOnly}
}

var (
	ErrRefundNotSendable     = errs.New("SALES_ORDER_REFUND_NOT_SENDABLE", "this refund can't be sent to its channel now: only a refund waiting by hand, failed, or one its channel has nothing for, that no channel refund is linked to, can be sent")
	ErrRefundSendModeUnknown = errs.New("SALES_ORDER_REFUND_SEND_MODE_UNKNOWN", "choose how to send the refund: through the gateway, or recorded in the channel only")
	ErrRefundSendUnsupported = errs.New("SALES_ORDER_REFUND_SEND_UNSUPPORTED", "this refund's order can't be sent to its channel from here (only a WooCommerce order's refund can)")
)

// RefundModeRoute is a route staff may send a refund through by hand,
// choosing how (one of SendModes).
type RefundModeRoute interface {
	RefundRoute
	SendModes() []RefundSendMode
}

// StaffSendable says whether staff may send the refund to its route now:
// open, with a route, not being sent, no route refund linked to it (one
// recorded or paid there is never sent again), and waiting by hand,
// failed (a clear refusal: no money moved), or checked by hand where
// nothing went out (never sent) or the route was read and has nothing that
// could be it (none found), or has it no more after it was paid
// (disappeared). The job reads the route again before it sends.
func (r SalesOrderRefund) StaffSendable(now time.Time) error {
	if r.InFlight(now) {
		return ErrRefundBeingSent
	}
	if !r.IsOpen() || r.ChannelRefundReference != "" {
		return ErrRefundNotSendable
	}
	switch r.Dispatch() {
	case DispatchByHand, DispatchFailed:
	case DispatchCheckByHand:
		if r.CheckOutcome != CheckNeverSent && r.CheckOutcome != CheckNoneFound && r.CheckOutcome != CheckDisappeared {
			return ErrRefundNotSendable
		}
	default:
		return ErrRefundNotSendable
	}
	if r.Route == "" {
		return ErrRefundSendUnsupported
	}
	return nil
}

// StaffSendRoute is the route of key when staff may send through it with
// mode: ErrRefundSendUnsupported for a route without modes,
// ErrRefundSendModeUnknown for a mode it does not offer.
func (rs RefundRoutes) StaffSendRoute(key string, mode RefundSendMode) (RefundModeRoute, error) {
	route, ok := rs.ByKey(key)
	if !ok {
		return nil, ErrRefundSendUnsupported
	}
	mr, ok := route.(RefundModeRoute)
	if !ok {
		return nil, ErrRefundSendUnsupported
	}
	if !mode.Valid() || !slices.Contains(mr.SendModes(), mode) {
		return nil, ErrRefundSendModeUnknown
	}
	return mr, nil
}

// StaffSendModes are the modes staff may send r with now; none when r is
// not sendable or its route offers none.
func (rs RefundRoutes) StaffSendModes(r SalesOrderRefund, now time.Time) []RefundSendMode {
	if r.StaffSendable(now) != nil {
		return nil
	}
	route, ok := rs.ByKey(r.Route)
	if !ok {
		return nil
	}
	mr, ok := route.(RefundModeRoute)
	if !ok {
		return nil
	}
	return mr.SendModes()
}
