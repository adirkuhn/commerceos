package oms

import (
	"context"
	"fmt"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// autoRefundSettingsGetter is omsDomain.AutoRefundSettingsRepository's read
// (ISP).
type autoRefundSettingsGetter interface {
	Get(ctx context.Context) (omsDomain.AutoRefundSettings, error)
}

// RefundRouting is what recording a refund needs to know of paying it
// back: the routes, and the shop's automatic-refund switches. Now is the
// clock (nil: time.Now).
type RefundRouting struct {
	Routes   omsDomain.RefundRoutes
	Settings autoRefundSettingsGetter
	Now      func() time.Time
}

func (r RefundRouting) RouteKeyFor(ctx context.Context, order omsDomain.SalesOrder) (string, error) {
	return r.Routes.RouteKeyFor(ctx, order)
}

// AutoRefundSettings runs in the caller's transaction. Without settings
// wired every route keeps its default.
func (r RefundRouting) AutoRefundSettings(ctx context.Context) (omsDomain.AutoRefundSettings, error) {
	if r.Settings == nil {
		return omsDomain.AutoRefundSettings{}, nil
	}
	return r.Settings.Get(ctx)
}

// StartDispatch is where a new refund on route starts, read in the
// caller's transaction: by hand without a route; for a route that decides
// per order (omsDomain.RefundSendPolicy: WooCommerce, per payment method)
// its answer, with why it waits by hand; for any other the shop's switch.
func (r RefundRouting) StartDispatch(ctx context.Context, order omsDomain.SalesOrder, route string) (omsDomain.RefundStart, error) {
	if route == "" {
		return omsDomain.RefundStart{State: omsDomain.DispatchByHand}, nil
	}
	if rt, ok := r.Routes.ByKey(route); ok {
		if policy, ok := rt.(omsDomain.RefundSendPolicy); ok {
			now := time.Now
			if r.Now != nil {
				now = r.Now
			}
			d, err := policy.SendDecision(ctx, order, now())
			if err != nil {
				return omsDomain.RefundStart{}, fmt.Errorf("refund route %s: %w", route, err)
			}
			if d.Send {
				return omsDomain.RefundStart{State: omsDomain.DispatchPending}, nil
			}
			return omsDomain.RefundStart{State: omsDomain.DispatchByHand, Note: d.Reason}, nil
		}
	}
	settings, err := r.AutoRefundSettings(ctx)
	if err != nil {
		return omsDomain.RefundStart{}, err
	}
	return omsDomain.RefundStart{State: settings.StartDispatch(route)}, nil
}
