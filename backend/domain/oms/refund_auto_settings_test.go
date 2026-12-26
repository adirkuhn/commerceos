package oms

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAutoRefundSettings_Defaults(t *testing.T) {
	var none AutoRefundSettings
	// CommerceOS's own payment connections kept sending refunds before
	// the setting existed; a sales channel's refund API moves real money
	// through a gateway nobody tried yet, so it waits until switched on.
	assert.True(t, none.Automatic(RefundRouteStripe))
	assert.True(t, none.Automatic(RefundRouteRevolut))
	// WooCommerce is set per payment method (WooRefundMethods), not by a
	// route switch: never automatic here.
	assert.False(t, none.Automatic(RefundRouteWooCommerce))
	assert.False(t, AutoRefundSettings{RefundRouteWooCommerce: true}.Automatic(RefundRouteWooCommerce), "an old saved switch is not read")
	assert.False(t, none.Automatic("bol"), "a route not known here is never automatic by default")
	assert.False(t, none.Automatic(""))
}

func TestAutoRefundSettings_SavedChoiceWins(t *testing.T) {
	s := AutoRefundSettings{RefundRouteStripe: false}
	assert.False(t, s.Automatic(RefundRouteStripe))
	assert.True(t, s.Automatic(RefundRouteRevolut), "a route without a saved choice keeps its default")
}

func TestAutoRefundSettings_StartDispatch(t *testing.T) {
	cases := []struct {
		name     string
		settings AutoRefundSettings
		route    string
		want     DispatchState
	}{
		{"no route: by hand", nil, "", DispatchByHand},
		{"stripe by default: sent", nil, RefundRouteStripe, DispatchPending},
		{"revolut by default: sent", nil, RefundRouteRevolut, DispatchPending},
		{"woocommerce by default: by hand", nil, RefundRouteWooCommerce, DispatchByHand},
		{"woocommerce's old switch is not read", AutoRefundSettings{RefundRouteWooCommerce: true}, RefundRouteWooCommerce, DispatchByHand},
		{"stripe switched off: by hand", AutoRefundSettings{RefundRouteStripe: false}, RefundRouteStripe, DispatchByHand},
		{"a route without a setting: by hand", AutoRefundSettings{"bol": true}, "bol", DispatchByHand},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, c.settings.StartDispatch(c.route))
		})
	}
}

func TestAutoRefundSettings_List(t *testing.T) {
	got := AutoRefundSettings{RefundRouteWooCommerce: true, RefundRouteStripe: false}.List()
	assert.Equal(t, []AutoRefundRouteSetting{
		{Route: RefundRouteStripe, Automatic: false, DefaultAutomatic: true},
		{Route: RefundRouteRevolut, Automatic: true, DefaultAutomatic: true},
	}, got)
}

func TestValidateAutoRefundChanges(t *testing.T) {
	assert.NoError(t, ValidateAutoRefundChanges(map[string]bool{RefundRouteStripe: true, RefundRouteRevolut: false}))
	assert.ErrorIs(t, ValidateAutoRefundChanges(map[string]bool{RefundRouteWooCommerce: true}), ErrRefundRouteUnknown, "set per payment method instead")
	assert.ErrorIs(t, ValidateAutoRefundChanges(map[string]bool{"bol": true}), ErrRefundRouteUnknown)
	assert.ErrorIs(t, ValidateAutoRefundChanges(map[string]bool{"": true}), ErrRefundRouteUnknown)
	assert.ErrorIs(t, ValidateAutoRefundChanges(map[string]bool{}), ErrRefundSettingsEmpty)
}

func TestWooAdminOrderURL(t *testing.T) {
	assert.Equal(t, "https://shop.example/wp-admin/admin.php?page=wc-orders&action=edit&id=1234",
		WooAdminOrderURL("https://shop.example/", "1234"))
	assert.Equal(t, "https://shop.example/store/wp-admin/admin.php?page=wc-orders&action=edit&id=77",
		WooAdminOrderURL("https://shop.example/store", "77"))
	assert.Empty(t, WooAdminOrderURL("", "1234"))
	assert.Empty(t, WooAdminOrderURL("https://shop.example", ""))
	assert.Empty(t, WooAdminOrderURL("javascript:alert(1)", "1"), "only an http(s) store gets a link")
	assert.Empty(t, WooAdminOrderURL("https://shop.example", "12&x=1"), "an order id is digits only")
}

func TestRefundsToPayFilter_Normalize(t *testing.T) {
	f, err := RefundsToPayFilter{}.Normalize()
	assert.NoError(t, err)
	assert.Equal(t, 1, f.Page)
	assert.Equal(t, 50, f.PerPage)

	f, err = RefundsToPayFilter{Page: 3, PerPage: 5000, States: []DispatchState{DispatchFailed, DispatchCheckByHand}}.Normalize()
	assert.NoError(t, err)
	assert.Equal(t, 3, f.Page)
	assert.Equal(t, MaxRefundsToPayPerPage, f.PerPage)

	for _, s := range []DispatchState{DispatchPaidByHand, DispatchPaidAutomatically, DispatchNotNeeded, "nonsense"} {
		_, err = RefundsToPayFilter{States: []DispatchState{s}}.Normalize()
		assert.ErrorIs(t, err, ErrRefundsToPayStateInvalid, s)
	}
}
