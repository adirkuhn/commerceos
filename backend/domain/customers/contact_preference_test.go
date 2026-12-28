package customers_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/customers"
)

func confirmed(ch customers.TrackingChannel) customers.Customer {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return customers.Customer{PhoneE164: "31612345678", PhoneConfirmedAt: &at, TrackingChannel: ch}
}

// #344: tracking messages go the way the customer chose; without a choice
// by email; WhatsApp only to a confirmed number, else email instead.
func TestTrackingRoute(t *testing.T) {
	cases := []struct {
		name                 string
		c                    customers.Customer
		connected, template  bool
		wantEmail, wantWhats bool
	}{
		{"no choice: email", customers.Customer{PhoneE164: "31612345678"}, true, true, true, false},
		{"email", confirmed(customers.TrackingEmail), true, true, true, false},
		{"whatsapp", confirmed(customers.TrackingWhatsApp), true, true, false, true},
		{"both", confirmed(customers.TrackingBoth), true, true, true, true},
		{"whatsapp not connected: email", confirmed(customers.TrackingWhatsApp), false, true, true, false},
		{"template without whatsapp: email", confirmed(customers.TrackingWhatsApp), true, false, true, false},
		{"number not confirmed: email", customers.Customer{PhoneE164: "31612345678", TrackingChannel: customers.TrackingWhatsApp}, true, true, true, false},
		{"no number: email", customers.Customer{TrackingChannel: customers.TrackingBoth}, true, true, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := c.c.TrackingRoute(c.connected, c.template)
			assert.Equal(t, c.wantEmail, r.Email, "email")
			assert.Equal(t, c.wantWhats, r.WhatsApp, "whatsapp")
		})
	}
}

func TestParseTrackingChannel(t *testing.T) {
	for _, s := range []string{"email", "whatsapp", "both"} {
		ch, err := customers.ParseTrackingChannel(s)
		assert.NoError(t, err)
		assert.Equal(t, s, string(ch))
	}
	_, err := customers.ParseTrackingChannel("sms")
	assert.ErrorIs(t, err, customers.ErrInvalidTrackingChannel)
	assert.Equal(t, customers.TrackingEmail, customers.Customer{}.Tracking(), "no choice reads as email")
}

// A merged customer takes the other's number with its confirmation, and
// its choice when it had none.
func TestMergedWith_carriesTheConfirmedNumberAndChoice(t *testing.T) {
	other := confirmed(customers.TrackingWhatsApp)
	got := customers.Customer{FirstName: "Ana"}.MergedWith(other)
	assert.Equal(t, "31612345678", got.PhoneE164)
	assert.NotNil(t, got.PhoneConfirmedAt)
	assert.Equal(t, customers.TrackingWhatsApp, got.TrackingChannel)

	kept := customers.Customer{PhoneE164: "31600000000", TrackingChannel: customers.TrackingEmail}.MergedWith(other)
	assert.Equal(t, "31600000000", kept.PhoneE164, "its own number stays")
	assert.Nil(t, kept.PhoneConfirmedAt, "not the other number's confirmation")
	assert.Equal(t, customers.TrackingEmail, kept.TrackingChannel)
}
