package oms

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func intPtr(v int) *int { return &v }

func TestNewWooRefundMethod_normalizesAndValidates(t *testing.T) {
	m, err := NewWooRefundMethod("  Stripe_iDEAL ", WooRefundThroughGateway, intPtr(30), 48)
	require.NoError(t, err)
	assert.Equal(t, WooRefundMethod{PaymentMethod: "stripe_ideal", Mode: WooRefundThroughGateway, MaxOrderAgeDays: intPtr(30), RecheckAfterHours: 48}, m)

	_, err = NewWooRefundMethod("", WooRefundByHand, nil, 0)
	assert.NoError(t, err, "orders without a payment method are a method of their own")

	long := make([]byte, MaxWooRefundPaymentMethodLength+1)
	for i := range long {
		long[i] = 'a'
	}
	cases := []struct {
		name   string
		method string
		mode   WooRefundMode
		age    *int
		hours  int
		want   error
	}{
		{"unknown mode", "bacs", "sometimes", nil, 0, ErrWooRefundModeUnknown},
		{"empty mode", "bacs", "", nil, 0, ErrWooRefundModeUnknown},
		{"age zero", "bacs", WooRefundByHand, intPtr(0), 0, ErrWooRefundMaxAgeInvalid},
		{"age negative", "bacs", WooRefundByHand, intPtr(-1), 0, ErrWooRefundMaxAgeInvalid},
		{"age too high", "bacs", WooRefundByHand, intPtr(MaxWooRefundOrderAgeDays + 1), 0, ErrWooRefundMaxAgeInvalid},
		{"hours negative", "bacs", WooRefundByHand, nil, -1, ErrWooRefundRecheckInvalid},
		{"hours too high", "bacs", WooRefundByHand, nil, MaxWooRefundRecheckAfterHours + 1, ErrWooRefundRecheckInvalid},
		{"method too long", string(long), WooRefundByHand, nil, 0, ErrWooRefundMethodInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := NewWooRefundMethod(c.method, c.mode, c.age, c.hours)
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestNewWooRefundMethod_copiesTheAge(t *testing.T) {
	age := 10
	m, err := NewWooRefundMethod("x", WooRefundRecordOnly, &age, 0)
	require.NoError(t, err)
	age = 99
	assert.Equal(t, 10, *m.MaxOrderAgeDays)
}

// No method is special in code: bank transfer, cash on delivery and
// orders without a method start by hand like any other.
func TestWooRefundMethods_everyMethodDefaultsToByHand(t *testing.T) {
	var none WooRefundMethods
	for _, pm := range []string{"stripe", "bacs", "cheque", "cod", "", "revolut_cc"} {
		assert.Equal(t, WooRefundByHand, none.For(pm).Mode, pm)
	}
	saved := WooRefundMethods{"stripe": {PaymentMethod: "stripe", Mode: WooRefundThroughGateway}}
	assert.Equal(t, WooRefundThroughGateway, saved.For(" STRIPE ").Mode, "any case")
}

func TestWooRefundMethod_Decide(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-2 * 24 * time.Hour)
	old := now.Add(-31 * 24 * time.Hour)
	cases := []struct {
		name   string
		m      WooRefundMethod
		paid   *time.Time
		send   bool
		record bool
		reason string
	}{
		{"gateway: sent", WooRefundMethod{PaymentMethod: "stripe", Mode: WooRefundThroughGateway}, &old, true, false, ""},
		{"record: sent to record only", WooRefundMethod{PaymentMethod: "bacs", Mode: WooRefundRecordOnly}, &recent, true, true, ""},
		{"by hand: not sent", WooRefundMethod{PaymentMethod: "bacs", Mode: WooRefundByHand}, &recent, false, false, "set to be paid back by hand"},
		{"empty method by hand", WooRefundMethod{Mode: WooRefundByHand}, &recent, false, false, "no payment method"},
		{"within the age limit", WooRefundMethod{PaymentMethod: "stripe", Mode: WooRefundThroughGateway, MaxOrderAgeDays: intPtr(30)}, &recent, true, false, ""},
		{"older than the limit", WooRefundMethod{PaymentMethod: "stripe", Mode: WooRefundThroughGateway, MaxOrderAgeDays: intPtr(30)}, &old, false, false, "more than 30 days ago"},
		{"record older than the limit", WooRefundMethod{PaymentMethod: "bacs", Mode: WooRefundRecordOnly, MaxOrderAgeDays: intPtr(30)}, &old, false, false, "more than 30 days ago"},
		{"not paid", WooRefundMethod{PaymentMethod: "stripe", Mode: WooRefundThroughGateway}, nil, false, false, "no payment date"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.m.Decide(c.paid, now)
			assert.Equal(t, c.send, d.Send)
			assert.Equal(t, c.record, d.RecordOnly)
			if c.reason == "" {
				assert.Empty(t, d.Reason)
			} else {
				assert.Contains(t, d.Reason, c.reason)
			}
		})
	}
}

func TestWooRefundMethod_Equal(t *testing.T) {
	a := WooRefundMethod{PaymentMethod: "x", Mode: WooRefundByHand, MaxOrderAgeDays: intPtr(3)}
	assert.True(t, a.Equal(WooRefundMethod{PaymentMethod: "x", Mode: WooRefundByHand, MaxOrderAgeDays: intPtr(3)}))
	assert.False(t, a.Equal(WooRefundMethod{PaymentMethod: "x", Mode: WooRefundByHand}))
	assert.False(t, a.Equal(WooRefundMethod{PaymentMethod: "x", Mode: WooRefundByHand, MaxOrderAgeDays: intPtr(4)}))
	assert.False(t, a.Equal(WooRefundMethod{PaymentMethod: "x", Mode: WooRefundRecordOnly, MaxOrderAgeDays: intPtr(3)}))
	assert.False(t, a.Equal(WooRefundMethod{PaymentMethod: "x", Mode: WooRefundByHand, MaxOrderAgeDays: intPtr(3), RecheckAfterHours: 1}))
	assert.True(t, WooRefundMethod{}.Equal(WooRefundMethod{}))
}

func TestWooRefundMethodList_unionOfSavedAndSeen(t *testing.T) {
	saved := []WooRefundMethod{
		{PaymentMethod: "stripe", Mode: WooRefundThroughGateway, MaxOrderAgeDays: intPtr(60)},
		{PaymentMethod: "old_gateway", Mode: WooRefundRecordOnly},
	}
	seen := []WooRefundMethodSeen{
		{PaymentMethod: "Stripe", Title: "Card", Orders: 4},
		{PaymentMethod: "bacs", Title: "Bank transfer", Orders: 2},
		{PaymentMethod: "", Orders: 1},
	}

	got := WooRefundMethodList(saved, seen)

	require.Len(t, got, 4)
	assert.Equal(t, WooRefundMethodEntry{WooRefundMethod: WooRefundMethod{PaymentMethod: ""}, Orders: 1}, withMode(got[0], ""))
	assert.Equal(t, WooRefundByHand, got[0].Mode)
	assert.Equal(t, "bacs", got[1].PaymentMethod)
	assert.Equal(t, WooRefundByHand, got[1].Mode, "never set: by hand")
	assert.False(t, got[1].Saved)
	assert.Equal(t, "Bank transfer", got[1].Title)
	assert.Equal(t, "old_gateway", got[2].PaymentMethod)
	assert.True(t, got[2].Saved, "saved, no order carries it any more")
	assert.Equal(t, 0, got[2].Orders)
	assert.Equal(t, "stripe", got[3].PaymentMethod)
	assert.Equal(t, WooRefundThroughGateway, got[3].Mode)
	assert.Equal(t, "Card", got[3].Title)
	assert.Equal(t, 4, got[3].Orders)
	assert.True(t, got[3].Saved)
}

func withMode(e WooRefundMethodEntry, mode WooRefundMode) WooRefundMethodEntry {
	e.Mode = mode
	return e
}

func TestWooRefundModes(t *testing.T) {
	assert.True(t, WooRefundThroughGateway.Sends())
	assert.True(t, WooRefundRecordOnly.Sends())
	assert.False(t, WooRefundByHand.Sends())
	assert.Len(t, WooRefundModes(), 3)
}
