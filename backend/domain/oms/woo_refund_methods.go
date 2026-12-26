package oms

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// How a WooCommerce order's refunds are paid back, per payment method the
// order was paid with (Woo's gateway id: stripe_ideal, bacs, ...). Nothing
// is decided in code: every method, bank transfer and cash on delivery
// included, starts by hand until the shop sets it otherwise.

// WooRefundMode is what happens to a new refund of an order paid with the
// method.
type WooRefundMode string

const (
	// WooRefundThroughGateway: the refund_dispatch job creates the refund
	// in WooCommerce and asks the gateway to pay it back (api_refund).
	WooRefundThroughGateway WooRefundMode = "gateway"
	// WooRefundRecordOnly: the job creates the refund in WooCommerce
	// without moving money (WooCommerce's manual refund); staff pay the
	// customer themselves and mark it paid.
	WooRefundRecordOnly WooRefundMode = "record"
	// WooRefundByHand: nothing is sent; staff pay it back by hand.
	WooRefundByHand WooRefundMode = "by_hand"
)

// WooRefundModes lists every mode.
func WooRefundModes() []WooRefundMode {
	return []WooRefundMode{WooRefundThroughGateway, WooRefundRecordOnly, WooRefundByHand}
}

// Valid: one of WooRefundModes.
func (m WooRefundMode) Valid() bool {
	for _, k := range WooRefundModes() {
		if m == k {
			return true
		}
	}
	return false
}

// Sends: the job sends the refund to WooCommerce (gateway or record).
func (m WooRefundMode) Sends() bool { return m == WooRefundThroughGateway || m == WooRefundRecordOnly }

// Limits of a method's setting (the database checks the same).
const (
	MaxWooRefundPaymentMethodLength = 100
	MaxWooRefundOrderAgeDays        = 3650
	MaxWooRefundRecheckAfterHours   = 720
)

var (
	ErrWooRefundModeUnknown      = errs.New("WOOCOMMERCE_REFUND_MODE_UNKNOWN", "choose how refunds are paid back: through the gateway, recorded in WooCommerce only, or by hand")
	ErrWooRefundMethodInvalid    = errs.New("WOOCOMMERCE_REFUND_METHOD_INVALID", "the payment method is at most 100 characters")
	ErrWooRefundMaxAgeInvalid    = errs.New("WOOCOMMERCE_REFUND_MAX_AGE_INVALID", "the order age limit is between 1 and 3650 days, or empty for no limit")
	ErrWooRefundRecheckInvalid   = errs.New("WOOCOMMERCE_REFUND_RECHECK_INVALID", "check again after is between 0 (off) and 720 hours")
	ErrWooRefundMethodsEmpty     = errs.New("WOOCOMMERCE_REFUND_METHODS_EMPTY", "say which payment method to change")
	ErrWooRefundMethodGivenTwice = errs.New("WOOCOMMERCE_REFUND_METHOD_TWICE", "a payment method is given twice")
)

// WooRefundMethod is the shop's setting for one WooCommerce payment
// method. PaymentMethod is the gateway id in lower case; "" is the orders
// that carry none. MaxOrderAgeDays: an order paid longer ago is paid back
// by hand (nil: no limit). RecheckAfterHours: read a sent refund again
// that long after (0: off).
type WooRefundMethod struct {
	PaymentMethod     string
	Mode              WooRefundMode
	MaxOrderAgeDays   *int
	RecheckAfterHours int
}

// WooRefundMethodKey is how a payment method is compared: trimmed, lower case.
func WooRefundMethodKey(paymentMethod string) string {
	return strings.ToLower(strings.TrimSpace(paymentMethod))
}

// DefaultWooRefundMethod is a method the shop never set: by hand.
func DefaultWooRefundMethod(paymentMethod string) WooRefundMethod {
	return WooRefundMethod{PaymentMethod: WooRefundMethodKey(paymentMethod), Mode: WooRefundByHand}
}

// NewWooRefundMethod checks and normalizes the shop's setting.
func NewWooRefundMethod(paymentMethod string, mode WooRefundMode, maxOrderAgeDays *int, recheckAfterHours int) (WooRefundMethod, error) {
	key := WooRefundMethodKey(paymentMethod)
	if len([]rune(key)) > MaxWooRefundPaymentMethodLength {
		return WooRefundMethod{}, ErrWooRefundMethodInvalid
	}
	if !mode.Valid() {
		return WooRefundMethod{}, ErrWooRefundModeUnknown
	}
	if maxOrderAgeDays != nil && (*maxOrderAgeDays < 1 || *maxOrderAgeDays > MaxWooRefundOrderAgeDays) {
		return WooRefundMethod{}, ErrWooRefundMaxAgeInvalid
	}
	if recheckAfterHours < 0 || recheckAfterHours > MaxWooRefundRecheckAfterHours {
		return WooRefundMethod{}, ErrWooRefundRecheckInvalid
	}
	var age *int
	if maxOrderAgeDays != nil {
		v := *maxOrderAgeDays
		age = &v
	}
	return WooRefundMethod{PaymentMethod: key, Mode: mode, MaxOrderAgeDays: age, RecheckAfterHours: recheckAfterHours}, nil
}

// Equal: the same setting.
func (m WooRefundMethod) Equal(o WooRefundMethod) bool {
	if m.PaymentMethod != o.PaymentMethod || m.Mode != o.Mode || m.RecheckAfterHours != o.RecheckAfterHours {
		return false
	}
	if m.MaxOrderAgeDays == nil || o.MaxOrderAgeDays == nil {
		return m.MaxOrderAgeDays == nil && o.MaxOrderAgeDays == nil
	}
	return *m.MaxOrderAgeDays == *o.MaxOrderAgeDays
}

// Decide is whether a refund of an order paid with this method, paid at
// datePaid, is sent now, and why not when it is not.
func (m WooRefundMethod) Decide(datePaid *time.Time, now time.Time) RefundSendDecision {
	name := m.PaymentMethod
	if name == "" {
		name = "no payment method"
	}
	if !m.Mode.Sends() {
		return RefundSendDecision{Reason: fmt.Sprintf("WooCommerce refunds of %s are set to be paid back by hand", name)}
	}
	if datePaid == nil {
		return RefundSendDecision{Reason: "the order has no payment date"}
	}
	if m.MaxOrderAgeDays != nil && now.Sub(*datePaid) > time.Duration(*m.MaxOrderAgeDays)*24*time.Hour {
		return RefundSendDecision{Reason: fmt.Sprintf("the order was paid more than %d days ago, the limit set for %s", *m.MaxOrderAgeDays, name)}
	}
	return RefundSendDecision{Send: true, RecordOnly: m.Mode == WooRefundRecordOnly}
}

// WooRefundMethods are the shop's saved settings, by WooRefundMethodKey.
type WooRefundMethods map[string]WooRefundMethod

// For is the setting of paymentMethod; the default (by hand) when not saved.
func (s WooRefundMethods) For(paymentMethod string) WooRefundMethod {
	if m, ok := s[WooRefundMethodKey(paymentMethod)]; ok {
		return m
	}
	return DefaultWooRefundMethod(paymentMethod)
}

// WooRefundMethodSeen is a payment method the shop's WooCommerce orders
// carry: what the last one called it and how many do.
type WooRefundMethodSeen struct {
	PaymentMethod string
	Title         string
	Orders        int
}

// WooRefundMethodEntry is one row of the settings: the method's setting
// (Saved: the shop set it) with what its orders say of it.
type WooRefundMethodEntry struct {
	WooRefundMethod
	Title  string
	Orders int
	Saved  bool
}

// WooRefundMethodList is every method the shop saved or its WooCommerce
// orders carry, saved ones with their setting, the others by hand;
// ordered by payment method.
func WooRefundMethodList(saved []WooRefundMethod, seen []WooRefundMethodSeen) []WooRefundMethodEntry {
	byKey := map[string]int{}
	out := make([]WooRefundMethodEntry, 0, len(saved)+len(seen))
	for _, m := range saved {
		byKey[m.PaymentMethod] = len(out)
		out = append(out, WooRefundMethodEntry{WooRefundMethod: m, Saved: true})
	}
	for _, s := range seen {
		key := WooRefundMethodKey(s.PaymentMethod)
		i, ok := byKey[key]
		if !ok {
			i = len(out)
			byKey[key] = i
			out = append(out, WooRefundMethodEntry{WooRefundMethod: DefaultWooRefundMethod(key)})
		}
		out[i].Title, out[i].Orders = s.Title, out[i].Orders+s.Orders
	}
	slices.SortStableFunc(out, func(a, b WooRefundMethodEntry) int { return strings.Compare(a.PaymentMethod, b.PaymentMethod) })
	return out
}

// WooRefundMethodRepository stores the shop's settings. Every method runs
// in the caller's tenant.WithTenant transaction.
type WooRefundMethodRepository interface {
	// List is every saved setting.
	List(ctx context.Context) ([]WooRefundMethod, error)
	// Seen are the payment methods of the shop's WooCommerce orders.
	Seen(ctx context.Context) ([]WooRefundMethodSeen, error)
	// Get is one method's saved setting, nil when not saved.
	Get(ctx context.Context, paymentMethod string) (*WooRefundMethod, error)
	// Save adds or replaces each setting by its payment method.
	Save(ctx context.Context, methods []WooRefundMethod) error
}

// RefundSendDecision is a route's answer whether a refund on it is sent
// now. RecordOnly: it is sent only to be recorded in the channel, without
// moving money -- staff still pay the customer. Reason: why it is not sent.
type RefundSendDecision struct {
	Send       bool
	RecordOnly bool
	Reason     string
}

// RefundSendPolicy is a route that decides per order whether its refunds
// are sent (WooCommerce: per payment method), where other routes follow
// the shop's route switch (AutoRefundSettings). It is asked when a refund
// is recorded and again right before every send. Runs in the caller's
// tenant.WithTenant transaction.
type RefundSendPolicy interface {
	SendDecision(ctx context.Context, order SalesOrder, now time.Time) (RefundSendDecision, error)
}

// RefundStart is where a new refund starts, and why it waits by hand.
type RefundStart struct {
	State DispatchState
	Note  string
}
