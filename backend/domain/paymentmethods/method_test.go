package paymentmethods_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/paymentmethods"
)

func ptr(s string) *string { return &s }

func TestNew(t *testing.T) {
	m, err := paymentmethods.New(" pos ", " Card ", "  Card terminal ", paymentmethods.KindCardOnline, ptr(" fa-1 "), false)
	require.NoError(t, err)
	assert.Equal(t, paymentmethods.Method{Channel: "pos", Code: "Card", Name: "Card terminal", Kind: paymentmethods.KindCardOnline, AccountID: ptr("fa-1")}, m)

	m, err = paymentmethods.New("woocommerce", "bacs", "", "", ptr(" "), true)
	require.NoError(t, err)
	assert.Nil(t, m.AccountID, "an empty account is none")
	assert.True(t, m.NotPaidAtCheckout)

	cases := map[string]struct {
		channel, code, name string
		kind                paymentmethods.Kind
		account             *string
		notPaid             bool
		want                error
	}{
		"unknown channel":      {"shop", "cash", "", "", nil, false, paymentmethods.ErrInvalid},
		"no code":              {"pos", " ", "", "", nil, false, paymentmethods.ErrInvalid},
		"code too long":        {"pos", string(make([]byte, 101)), "", "", nil, false, paymentmethods.ErrInvalid},
		"name on two lines":    {"pos", "cash", "a\nb", "", nil, false, paymentmethods.ErrNameInvalid},
		"name too long":        {"pos", "cash", string(make([]rune, 101)), "", nil, false, paymentmethods.ErrNameInvalid},
		"unknown kind":         {"pos", "cash", "", "gift", nil, false, paymentmethods.ErrKindInvalid},
		"account and not paid": {"pos", "cash", "", "", ptr("fa-1"), true, paymentmethods.ErrAccountAndNotPaid},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := paymentmethods.New(c.channel, c.code, c.name, c.kind, c.account, c.notPaid)
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestKey(t *testing.T) {
	a := paymentmethods.Method{Channel: "pos", Code: "Card"}
	b := paymentmethods.Method{Channel: "pos", Code: "card"}
	c := paymentmethods.Method{Channel: "woocommerce", Code: "card"}
	assert.Equal(t, a.Key(), b.Key(), "a code matches whatever its case")
	assert.NotEqual(t, a.Key(), c.Key(), "a code means a different thing per channel")
}

func TestSuggest(t *testing.T) {
	accounts := []paymentmethods.Account{
		{ID: "fa-bank", Kind: "bank", Active: true},
		{ID: "fa-cash", Kind: "cash", Active: true},
		{ID: "fa-stripe", Kind: "payment_provider", Provider: "stripe", Active: true},
		{ID: "fa-revolut", Kind: "payment_provider", Provider: "revolut", Active: true},
		{ID: "fa-revolut-old", Kind: "payment_provider", Provider: "revolut", Active: false},
	}
	cases := map[string]struct {
		channel, code string
		want          *paymentmethods.Suggestion
	}{
		"stripe":           {"woocommerce", "stripe_cc", &paymentmethods.Suggestion{AccountID: ptr("fa-stripe")}},
		"plain stripe":     {"woocommerce", "Stripe", &paymentmethods.Suggestion{AccountID: ptr("fa-stripe")}},
		"revolut gateway":  {"woocommerce", "revolut_pay", &paymentmethods.Suggestion{AccountID: ptr("fa-revolut")}},
		"bank transfer":    {"woocommerce", "BACS", &paymentmethods.Suggestion{NotPaidAtCheckout: true}},
		"cash on delivery": {"woocommerce", "cod", &paymentmethods.Suggestion{NotPaidAtCheckout: true}},
		"cheque":           {"woocommerce", "cheque", &paymentmethods.Suggestion{NotPaidAtCheckout: true}},
		"cash":             {"pos", "Cash", &paymentmethods.Suggestion{AccountID: ptr("fa-cash")}},
		"card at the till": {"pos", "Card", nil},
		"unknown":          {"woocommerce", "mollie_ideal", nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.want, paymentmethods.Suggest(c.channel, c.code, accounts))
		})
	}

	t.Run("no suggestion when two accounts fit", func(t *testing.T) {
		two := append(accounts, paymentmethods.Account{ID: "fa-cash-2", Kind: "cash", Active: true})
		assert.Nil(t, paymentmethods.Suggest("pos", "cash", two))
	})
	t.Run("no suggestion without an account", func(t *testing.T) {
		assert.Nil(t, paymentmethods.Suggest("woocommerce", "stripe", nil))
	})
}
