package customers_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/customers"
)

func TestNormalizePhoneE164(t *testing.T) {
	for in, want := range map[string]string{
		"+31 6 1234 5678":     "31612345678",
		"0031-6-12345678":     "31612345678",
		"(+55) 11 98765.4321": "5511987654321",
		"31612345678":         "31612345678",
	} {
		got, err := customers.NormalizePhoneE164(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "06 12345678", "+31 6 12a45678", "+1234", "+1234567890123456"} {
		_, err := customers.NormalizePhoneE164(bad)
		assert.ErrorIs(t, err, customers.ErrInvalidPhone, bad)
	}
}

var t0 = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// #344: a one-time code proves the number is the customer's: it expires,
// takes a few tries, and works once.
func TestPhoneVerification(t *testing.T) {
	v, code, err := customers.NewPhoneVerification("c-1", "31612345678", t0)
	require.NoError(t, err)
	assert.Len(t, code, 6)
	assert.NotContains(t, string(v.CodeHash), code, "only its hash is kept")
	assert.Equal(t, t0.Add(customers.PhoneCodeTTL), v.ExpiresAt)

	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	assert.ErrorIs(t, v.Confirm(wrong, t0.Add(time.Minute)), customers.ErrPhoneCodeWrong)
	assert.Equal(t, 1, v.Attempts)
	require.NoError(t, v.Confirm(code, t0.Add(2*time.Minute)))
	require.NotNil(t, v.ConfirmedAt)
	assert.ErrorIs(t, v.Confirm(code, t0.Add(3*time.Minute)), customers.ErrPhoneCodeUsed, "once only")
}

func TestPhoneVerification_expires(t *testing.T) {
	v, code, err := customers.NewPhoneVerification("c-1", "31612345678", t0)
	require.NoError(t, err)
	assert.ErrorIs(t, v.Confirm(code, t0.Add(customers.PhoneCodeTTL)), customers.ErrPhoneCodeExpired)
}

func TestPhoneVerification_tooManyAttempts(t *testing.T) {
	v, code, err := customers.NewPhoneVerification("c-1", "31612345678", t0)
	require.NoError(t, err)
	for i := 0; i < customers.PhoneCodeMaxAttempts; i++ {
		assert.ErrorIs(t, v.Confirm("x", t0), customers.ErrPhoneCodeWrong)
	}
	assert.ErrorIs(t, v.Confirm(code, t0), customers.ErrPhoneCodeTooManyAttempts, "even the right code, once the tries are used up")
}

func TestPhoneCodeAllowed(t *testing.T) {
	assert.NoError(t, customers.PhoneCodeAllowed(customers.PhoneCodesPerNumber-1, customers.PhoneCodesPerCustomer-1))
	assert.ErrorIs(t, customers.PhoneCodeAllowed(customers.PhoneCodesPerNumber, 0), customers.ErrPhoneCodeRateLimited)
	assert.ErrorIs(t, customers.PhoneCodeAllowed(0, customers.PhoneCodesPerCustomer), customers.ErrPhoneCodeRateLimited)
}

func TestConfirmPhone_andStopWhatsApp(t *testing.T) {
	c := customers.Customer{ID: "c-1", TrackingChannel: customers.TrackingEmail}
	c.ConfirmPhone("31612345678", t0)
	assert.True(t, c.PhoneConfirmed())
	assert.Equal(t, "31612345678", c.PhoneE164)

	c.TrackingChannel = customers.TrackingBoth
	c.StopWhatsApp()
	assert.False(t, c.PhoneConfirmed(), "WhatsApp is never used again until confirmed again")
	assert.Equal(t, "31612345678", c.PhoneE164, "the number is kept, to know who writes")
	assert.Equal(t, customers.TrackingEmail, c.TrackingChannel)

	w := customers.Customer{TrackingChannel: customers.TrackingWhatsApp, PhoneE164: "1", PhoneConfirmedAt: &t0}
	w.StopWhatsApp()
	assert.Equal(t, customers.TrackingEmail, w.TrackingChannel)
}

func TestPhoneCodeText(t *testing.T) {
	assert.Contains(t, customers.PhoneCodeText("123456", "pt-BR"), "123456")
	assert.Contains(t, customers.PhoneCodeText("123456", "nl"), "code")
	assert.Contains(t, customers.PhoneCodeText("123456", "xx"), "Your code")
}
