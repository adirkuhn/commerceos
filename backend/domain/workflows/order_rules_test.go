package workflows_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

var ruleDay = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func ruleInput() workflows.RuleInput {
	return workflows.RuleInput{Name: " Shipped Woo ", Enabled: true, Sources: []string{"woocommerce", "woocommerce"},
		PaymentMethods: []string{" ideal "}, TriggerStatus: "shipped", Action: "issue", SendEmail: true, Settle: true}
}

func TestNewOrderRule(t *testing.T) {
	r, err := workflows.NewOrderRule("t", "w", ruleInput(), ruleDay)
	require.NoError(t, err)
	assert.Equal(t, "Shipped Woo", r.Name)
	assert.Equal(t, []oms.SalesOrderSource{oms.SalesOrderSourceWooCommerce}, r.Sources)
	assert.Equal(t, []string{"ideal"}, r.PaymentMethods)
	assert.Equal(t, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), *r.ActiveFrom, "turned on today")
}

func TestOrderRule_ActiveFromMovesOnlyWhenTurnedOnAgain(t *testing.T) {
	r, err := workflows.NewOrderRule("t", "w", ruleInput(), ruleDay)
	require.NoError(t, err)
	later := ruleDay.AddDate(0, 0, 5)

	require.NoError(t, r.Revise(ruleInput(), later))
	assert.Equal(t, 3, r.ActiveFrom.Day(), "still on: the start stays")

	off := ruleInput()
	off.Enabled = false
	require.NoError(t, r.Revise(off, later))
	require.NoError(t, r.Revise(ruleInput(), later))
	assert.Equal(t, 8, r.ActiveFrom.Day(), "on again: starts again")

	disabled := ruleInput()
	disabled.Enabled = false
	fresh, err := workflows.NewOrderRule("t", "w", disabled, ruleDay)
	require.NoError(t, err)
	assert.Nil(t, fresh.ActiveFrom)
}

func TestOrderRule_Refused(t *testing.T) {
	cases := map[string]struct {
		edit func(*workflows.RuleInput)
		want error
	}{
		"no name":        {func(in *workflows.RuleInput) { in.Name = " " }, workflows.ErrRuleNameRequired},
		"long name":      {func(in *workflows.RuleInput) { in.Name = strings.Repeat("x", 81) }, workflows.ErrRuleNameTooLong},
		"channel":        {func(in *workflows.RuleInput) { in.Sources = []string{"amazon"} }, workflows.ErrRuleUnknownSource},
		"status":         {func(in *workflows.RuleInput) { in.TriggerStatus = "cancelled" }, workflows.ErrRuleInvalidStatus},
		"action":         {func(in *workflows.RuleInput) { in.Action = "book" }, workflows.ErrRuleInvalidAction},
		"email on draft": {func(in *workflows.RuleInput) { in.Action, in.Settle = "draft", false }, workflows.ErrRuleEmailNeedsIssue},
		"empty method":   {func(in *workflows.RuleInput) { in.PaymentMethods = []string{" "} }, workflows.ErrRuleBadPayment},
		"settle a draft": {func(in *workflows.RuleInput) { in.Action, in.SendEmail, in.Settle = "draft", false, true }, workflows.ErrRuleSettleNeedsIssue},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := ruleInput()
			tc.edit(&in)
			_, err := workflows.NewOrderRule("t", "w", in, ruleDay)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

// An emailed invoice must record the checkout payment (#205): without it a
// paid order's invoice asks the customer to pay again.
func TestOrderRule_EmailNeedsSettle(t *testing.T) {
	for name, c := range map[string]struct {
		email, settle bool
		want          error
	}{
		"email without settle": {true, false, workflows.ErrRuleEmailNeedsSettle},
		"email with settle":    {true, true, nil},
		"no email, settle":     {false, true, nil},
		"no email, no settle":  {false, false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			in := ruleInput()
			in.SendEmail, in.Settle = c.email, c.settle
			_, err := workflows.NewOrderRule("t", "w", in, ruleDay)
			if c.want == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, c.want)
			}
		})
	}
}

func TestOrderRule_Matches(t *testing.T) {
	r, err := workflows.NewOrderRule("t", "w", ruleInput(), ruleDay)
	require.NoError(t, err)
	order := workflows.OrderFacts{Source: oms.SalesOrderSourceWooCommerce, PaymentMethod: "iDEAL", Status: oms.SalesOrderStatusShipped, CreatedAt: ruleDay}

	assert.True(t, r.Matches(order))
	for name, edit := range map[string]func(*workflows.OrderFacts){
		"other channel": func(o *workflows.OrderFacts) { o.Source = oms.SalesOrderSourceBol },
		"other payment": func(o *workflows.OrderFacts) { o.PaymentMethod = "cod" },
		"other status":  func(o *workflows.OrderFacts) { o.Status = oms.SalesOrderStatusCompleted },
		"older order":   func(o *workflows.OrderFacts) { o.CreatedAt = ruleDay.AddDate(0, 0, -1) },
	} {
		o := order
		edit(&o)
		assert.False(t, r.Matches(o), name)
	}

	any := ruleInput()
	any.Sources, any.PaymentMethods = nil, nil
	all, err := workflows.NewOrderRule("t", "w", any, ruleDay)
	require.NoError(t, err)
	assert.True(t, all.Matches(workflows.OrderFacts{Source: oms.SalesOrderSourcePOS, Status: oms.SalesOrderStatusShipped, CreatedAt: ruleDay}), "empty lists are any")

	all.Enabled = false
	assert.False(t, all.Matches(order), "off")
}

// A rule can pick orders by the shop's payment methods (#92): by kind, by
// the account the money goes to, or every method paid at checkout -- or by
// code. Any one of them is enough.
func TestOrderRule_MatchesByPaymentMethod(t *testing.T) {
	in := ruleInput()
	in.PaymentMethods = []string{"cod"}
	in.PaymentKinds = []string{"voucher", " voucher "}
	in.PaymentAccounts = []string{" fa-stripe "}
	r, err := workflows.NewOrderRule("t", "w", in, ruleDay)
	require.NoError(t, err)
	assert.Equal(t, []string{"voucher"}, r.PaymentKinds)
	assert.Equal(t, []string{"fa-stripe"}, r.PaymentAccounts)
	order := workflows.OrderFacts{Source: oms.SalesOrderSourceWooCommerce, Status: oms.SalesOrderStatusShipped, CreatedAt: ruleDay}

	for name, c := range map[string]struct {
		facts func(*workflows.OrderFacts)
		want  bool
	}{
		"by code":                   {func(o *workflows.OrderFacts) { o.PaymentMethod = "COD" }, true},
		"by kind":                   {func(o *workflows.OrderFacts) { o.PaymentMethod, o.PaymentKind = "giftcard", "voucher" }, true},
		"by account":                {func(o *workflows.OrderFacts) { o.PaymentMethod, o.PaymentAccountID = "stripe_twint", "fa-stripe" }, true},
		"another account":           {func(o *workflows.OrderFacts) { o.PaymentMethod, o.PaymentAccountID = "revolut_cc", "fa-revolut" }, false},
		"a method the shop not set": {func(o *workflows.OrderFacts) { o.PaymentMethod = "stripe_twint" }, false},
	} {
		o := order
		c.facts(&o)
		assert.Equal(t, c.want, r.Matches(o), name)
	}

	checkout := ruleInput()
	checkout.PaymentMethods, checkout.PaidAtCheckout = nil, true
	paid, err := workflows.NewOrderRule("t", "w", checkout, ruleDay)
	require.NoError(t, err)
	o := order
	o.PaymentMethod, o.PaymentAccountID = "stripe_ideal", "fa-stripe"
	assert.True(t, paid.Matches(o), "a method paid into an account is paid at checkout")
	o.PaymentAccountID = ""
	assert.False(t, paid.Matches(o), "not set, or not paid at checkout")

	bad := ruleInput()
	bad.PaymentKinds = []string{"gift"}
	_, err = workflows.NewOrderRule("t", "w", bad, ruleDay)
	assert.ErrorIs(t, err, workflows.ErrRuleBadPayment)
	bad = ruleInput()
	bad.PaymentAccounts = []string{" "}
	_, err = workflows.NewOrderRule("t", "w", bad, ruleDay)
	assert.ErrorIs(t, err, workflows.ErrRuleBadPayment)
}

func TestFirstMatch(t *testing.T) {
	a, _ := workflows.NewOrderRule("t", "w", ruleInput(), ruleDay)
	b, _ := workflows.NewOrderRule("t", "w", func() workflows.RuleInput { in := ruleInput(); in.Name = "b"; in.Sources = nil; return in }(), ruleDay)
	order := workflows.OrderFacts{Source: oms.SalesOrderSourceWooCommerce, PaymentMethod: "ideal", Status: oms.SalesOrderStatusShipped, CreatedAt: ruleDay}

	got, ok := workflows.FirstMatch([]workflows.OrderRule{*a, *b}, order)
	require.True(t, ok)
	assert.Equal(t, a.Name, got.Name)

	_, ok = workflows.FirstMatch([]workflows.OrderRule{*a, *b}, workflows.OrderFacts{Status: oms.SalesOrderStatusPending})
	assert.False(t, ok)
}

func TestOrderRule_Settle(t *testing.T) {
	in := ruleInput()
	in.Settle = true
	r, err := workflows.NewOrderRule("t", "w", in, ruleDay)
	require.NoError(t, err)
	assert.True(t, r.Settle)
}

func TestOrderRule_HoldZeroVATIsKeptAsGiven(t *testing.T) {
	in := ruleInput()
	in.HoldZeroVAT = true
	r, err := workflows.NewOrderRule("t", "w", in, ruleDay)
	require.NoError(t, err)
	assert.True(t, r.HoldZeroVAT)

	in.HoldZeroVAT = false
	require.NoError(t, r.Revise(in, ruleDay))
	assert.False(t, r.HoldZeroVAT, "turned off: invoices with 0% lines are issued")
}
