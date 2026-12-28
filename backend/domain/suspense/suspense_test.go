package suspense_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/suspense"
)

func TestPayment_MoneyIn_is_signed_the_way_the_money_goes(t *testing.T) {
	assert.Equal(t, int64(100), suspense.Payment{Kind: suspense.InvoicePayment, AmountMinor: 100}.MoneyIn(), "a customer paid")
	assert.Equal(t, int64(-100), suspense.Payment{Kind: suspense.InvoicePayment, AmountMinor: -100}.MoneyIn(), "paid back to a customer")
	assert.Equal(t, int64(-100), suspense.Payment{Kind: suspense.IncomingPayment, AmountMinor: 100}.MoneyIn(), "a bill paid")
	assert.Equal(t, int64(100), suspense.Payment{Kind: suspense.IncomingPayment, AmountMinor: -100}.MoneyIn(), "a supplier refunded")
}

// The suspense account in the journal, debit positive: a payment received
// without its bank transaction debits it, money in on the bank that is
// not matched credits it. Whatever the two lists do not explain is other.
func TestNewSummary_explains_the_suspense_balance(t *testing.T) {
	// 300 received by hand (waiting), 120 in on the bank unmatched, 50 out
	// on the bank unmatched; 25 more debit from a purchase line without a
	// category.
	balance := int64(300 - 120 + 50 + 25)

	s := suspense.NewSummary(balance, suspense.Totals{Count: 2, MoneyInMinor: 120 - 50}, suspense.Totals{Count: 1, MoneyInMinor: 300})

	assert.Equal(t, suspense.Summary{
		BalanceMinor: balance,
		Bank:         suspense.Totals{Count: 2, MoneyInMinor: 70},
		Payments:     suspense.Totals{Count: 1, MoneyInMinor: 300},
		OtherMinor:   25,
	}, s)
	assert.False(t, s.Clear())
}

func TestSummary_Clear_when_nothing_waits(t *testing.T) {
	assert.True(t, suspense.NewSummary(0, suspense.Totals{}, suspense.Totals{}).Clear())
	// A payment and its transaction both waiting cancel on the account,
	// but both still need matching.
	assert.False(t, suspense.NewSummary(0, suspense.Totals{Count: 1, MoneyInMinor: 10}, suspense.Totals{Count: 1, MoneyInMinor: 10}).Clear())
}

func TestPaymentKind_Valid(t *testing.T) {
	assert.True(t, suspense.InvoicePayment.Valid())
	assert.True(t, suspense.IncomingPayment.Valid())
	assert.False(t, suspense.PaymentKind("order").Valid())
}
