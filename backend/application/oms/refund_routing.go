package oms

import (
	"context"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// autoRefundSettingsGetter is omsDomain.AutoRefundSettingsRepository's read
// (ISP).
type autoRefundSettingsGetter interface {
	Get(ctx context.Context) (omsDomain.AutoRefundSettings, error)
}

// RefundRouting is what recording a refund needs to know of paying it
// back: the routes, and the shop's automatic-refund switches.
type RefundRouting struct {
	Routes   omsDomain.RefundRoutes
	Settings autoRefundSettingsGetter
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
