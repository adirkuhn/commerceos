package workflows_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestNewRuleSettings(t *testing.T) {
	s, err := workflows.NewRuleSettings(" Kassaverkoop ", []workflows.PaymentAccount{
		{PaymentMethod: " Revolut ", AccountID: "acc-revolut"},
		{PaymentMethod: "cash", AccountID: "acc-till"},
	})

	require.NoError(t, err)
	assert.Equal(t, "Kassaverkoop", s.WalkInName)
	assert.Equal(t, []workflows.PaymentAccount{{PaymentMethod: "Revolut", AccountID: "acc-revolut"}, {PaymentMethod: "cash", AccountID: "acc-till"}}, s.PaymentAccounts)

	id, ok := s.AccountFor("revolut")
	assert.True(t, ok, "a payment method matches whatever its case")
	assert.Equal(t, "acc-revolut", id)
	_, ok = s.AccountFor("stripe_card")
	assert.False(t, ok)
}

func TestNewRuleSettings_Empty(t *testing.T) {
	s, err := workflows.NewRuleSettings("", nil)
	require.NoError(t, err)
	assert.Equal(t, "", s.WalkInName, "the standard name in the invoice's language")
	assert.Equal(t, []workflows.PaymentAccount{}, s.PaymentAccounts)
}

func TestNewRuleSettings_Refused(t *testing.T) {
	cases := map[string]struct {
		name     string
		accounts []workflows.PaymentAccount
		want     error
	}{
		"long name":     {strings.Repeat("x", 101), nil, workflows.ErrRuleWalkInNameInvalid},
		"two-line name": {"a\\nb", nil, workflows.ErrRuleWalkInNameInvalid},
		"empty method":  {"", []workflows.PaymentAccount{{PaymentMethod: " ", AccountID: "a"}}, workflows.ErrRuleBadPayment},
		"no account":    {"", []workflows.PaymentAccount{{PaymentMethod: "cash", AccountID: " "}}, workflows.ErrRulePaymentAccountRequired},
		"method twice":  {"", []workflows.PaymentAccount{{PaymentMethod: "cash", AccountID: "a"}, {PaymentMethod: "Cash", AccountID: "b"}}, workflows.ErrRulePaymentMethodTwice},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := workflows.NewRuleSettings(strings.ReplaceAll(tc.name, "\\n", "\n"), tc.accounts)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}
