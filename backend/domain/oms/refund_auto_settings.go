package oms

import (
	"context"
	"net/url"
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Sending refunds automatically, per route (#295, part 2). The shop
// chooses, per route, whether a new refund on it is sent by the
// refund_dispatch job (pending) or waits for staff (by hand, its route
// remembered). The choice is read when the refund is recorded only:
// switching a route on never sends the refunds already waiting by hand,
// and switching it off leaves refunds already pending as they are.

// The routes a shop can switch (RefundRoute.Key of each).
const (
	RefundRouteWooCommerce = "woocommerce"
	RefundRouteStripe      = "stripe"
	RefundRouteRevolut     = "revolut"
)

// autoRefundRoutes are the switchable routes, in the order the settings
// list them, each with its default. Stripe and Revolut are CommerceOS's
// own payment connections, which sent refunds before this setting
// existed: on. A sales channel's refund API pays through a gateway plugin
// nobody tried yet (plugins differ in what they can refund): off until
// the shop tried one real refund and switches it on.
var autoRefundRoutes = []struct {
	route     string
	automatic bool
}{
	{RefundRouteWooCommerce, false},
	{RefundRouteStripe, true},
	{RefundRouteRevolut, true},
}

var (
	ErrRefundRouteUnknown  = errs.New("REFUND_ROUTE_UNKNOWN", "there is no such refund route to switch")
	ErrRefundSettingsEmpty = errs.New("REFUND_SETTINGS_EMPTY", "say which refund route to switch")
)

// AutoRefundSettings are the shop's saved choices, by route. A route
// without one takes its default.
type AutoRefundSettings map[string]bool

// AutoRefundRouteSetting is one route's switch as the settings show it.
type AutoRefundRouteSetting struct {
	Route            string
	Automatic        bool
	DefaultAutomatic bool
}

func defaultAutomatic(route string) (bool, bool) {
	for _, r := range autoRefundRoutes {
		if r.route == route {
			return r.automatic, true
		}
	}
	return false, false
}

// Automatic says whether a new refund on route is sent by itself. A
// route that is not switchable never is.
func (s AutoRefundSettings) Automatic(route string) bool {
	def, known := defaultAutomatic(route)
	if !known {
		return false
	}
	if v, ok := s[route]; ok {
		return v
	}
	return def
}

// StartDispatch is where a new refund on route starts: pending (the job
// sends it) when the route is automatic, by hand otherwise -- also when
// the order has no route at all.
func (s AutoRefundSettings) StartDispatch(route string) DispatchState {
	if route != "" && s.Automatic(route) {
		return DispatchPending
	}
	return DispatchByHand
}

// List is every switchable route with its switch.
func (s AutoRefundSettings) List() []AutoRefundRouteSetting {
	out := make([]AutoRefundRouteSetting, len(autoRefundRoutes))
	for i, r := range autoRefundRoutes {
		out[i] = AutoRefundRouteSetting{Route: r.route, Automatic: s.Automatic(r.route), DefaultAutomatic: r.automatic}
	}
	return out
}

// ValidateAutoRefundChanges checks staff's switches: at least one, each
// for a switchable route.
func ValidateAutoRefundChanges(changes map[string]bool) error {
	if len(changes) == 0 {
		return ErrRefundSettingsEmpty
	}
	for route := range changes {
		if _, known := defaultAutomatic(route); !known {
			return ErrRefundRouteUnknown
		}
	}
	return nil
}

// AutoRefundSettingsRepository stores the shop's switches. Both methods
// run in the caller's tenant.WithTenant transaction.
type AutoRefundSettingsRepository interface {
	Get(ctx context.Context) (AutoRefundSettings, error)
	Set(ctx context.Context, route string, automatic bool) error
}

// WooAdminOrderURL is the order's page in the WooCommerce shop's admin,
// "" when it can't be told. The HPOS order screen; WooCommerce sends a
// shop that still keeps orders as posts on to post.php by itself.
func WooAdminOrderURL(storeURL, externalOrderID string) string {
	if externalOrderID == "" || strings.Trim(externalOrderID, "0123456789") != "" {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(storeURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return strings.TrimRight(u.String(), "/") + "/wp-admin/admin.php?page=wc-orders&action=edit&id=" + externalOrderID
}
