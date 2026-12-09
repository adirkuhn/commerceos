package banking_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
)

// payoutSetup is a bank account, a Stripe account and a Stripe payout of
// 97.00 into the bank, for orders of 100.00.
func payoutSetup(t *testing.T) (*bankingapp.Service, matchDeps, banking.Transaction, string) {
	t.Helper()
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	stripe, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Stripe", Kind: banking.KindPaymentProvider,
		Provider: banking.ProviderStripe, Currency: "EUR", Active: true})
	require.NoError(t, err)
	d.match.orders = []banking.ProviderOrder{{OrderID: "o1", Number: "CO-1", TotalMinor: 6000}, {OrderID: "o2", Number: "CO-2", TotalMinor: 4000}}
	d.match.feeAccount = "fees-1"
	tx := manualTx(t, svc, a.ID, 9700, "STRIPE PAYOUT")
	return svc, d, *tx, stripe.ID
}

// feeTxOf is the fee transaction booked for a payout, nil when none.
func feeTxOf(d matchDeps, payoutID string) *banking.Transaction {
	for _, t := range d.repo.txs {
		if t.PayoutOf != nil && *t.PayoutOf == payoutID {
			return &t
		}
	}
	return nil
}

func TestBookPayout_SplitsGrossFeeAndNet(t *testing.T) {
	svc, d, tx, stripe := payoutSetup(t)

	r, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
	require.NoError(t, err)

	assert.Equal(t, banking.PayoutSplit{GrossMinor: 10000, FeeMinor: 300, NetMinor: 9700, Detail: banking.FeeEstimated}, r.Split)
	assert.Equal(t, banking.Matched, r.Matches.Transaction.State(), "the net moves from the provider account")
	require.Len(t, r.Matches.Allocations, 1)
	assert.Equal(t, stripe, *r.Matches.Allocations[0].CounterAccountID)

	fee := feeTxOf(d, tx.ID)
	require.NotNil(t, fee, "the fee is booked on the provider account")
	assert.Equal(t, stripe, fee.AccountID)
	assert.Equal(t, int64(-300), fee.AmountMinor)
	assert.Equal(t, tx.BookingDate, fee.BookingDate)
	assert.Equal(t, int64(-300), fee.LinkedMinor, "and matched on the payment fees account")
	var onFees bool
	for _, a := range d.match.allocs {
		if a.TransactionID == fee.ID && a.LedgerAccountID != nil && *a.LedgerAccountID == "fees-1" {
			onFees = true
		}
	}
	assert.True(t, onFees)
	assert.Contains(t, d.outbox.Subjects(), "bank.payout.booked")
}

func TestBookPayout_TypedFee(t *testing.T) {
	svc, d, tx, stripe := payoutSetup(t)
	fee := int64(250)

	r, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe, FeeMinor: &fee})
	require.NoError(t, err)
	assert.Equal(t, banking.FeeTyped, r.Split.Detail)
	assert.Equal(t, int64(9950), r.Split.GrossMinor)
	assert.Equal(t, int64(-250), feeTxOf(d, tx.ID).AmountMinor)
}

func TestBookPayout_NoOrdersBooksTheNetAlone(t *testing.T) {
	svc, d, tx, stripe := payoutSetup(t)
	d.match.orders = nil
	d.match.feeAccount = ""

	r, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
	require.NoError(t, err)
	assert.Equal(t, banking.FeeUnknown, r.Split.Detail)
	assert.Equal(t, banking.Matched, r.Matches.Transaction.State())
	assert.Nil(t, feeTxOf(d, tx.ID), "no fee transaction without a fee")
}

func TestBookPayout_Refusals(t *testing.T) {
	t.Run("a fee needs the payment fees account", func(t *testing.T) {
		svc, d, tx, stripe := payoutSetup(t)
		d.match.feeAccount = ""
		_, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
		assert.ErrorIs(t, err, banking.ErrPayoutFeeAccount)
	})
	t.Run("only once", func(t *testing.T) {
		svc, _, tx, stripe := payoutSetup(t)
		_, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
		require.NoError(t, err)
		_, err = svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
		assert.ErrorIs(t, err, banking.ErrPayoutAlreadyBooked)
	})
	t.Run("from a payment provider account", func(t *testing.T) {
		svc, _, tx, _ := payoutSetup(t)
		_, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: tx.AccountID})
		assert.ErrorIs(t, err, banking.ErrInvalidProvider)
	})
	t.Run("money coming in", func(t *testing.T) {
		svc, _, tx, stripe := payoutSetup(t)
		out := manualTx(t, svc, tx.AccountID, -500, "out")
		_, err := svc.BookPayout(shopCtx(), out.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
		assert.ErrorIs(t, err, banking.ErrPayoutNotIncoming)
	})
}

func TestUnlinkPayout_RemovesItsFee(t *testing.T) {
	svc, d, tx, stripe := payoutSetup(t)
	r, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
	require.NoError(t, err)
	fee := feeTxOf(d, tx.ID)
	require.NotNil(t, fee)

	m, err := svc.Unlink(shopCtx(), tx.ID, bankingapp.UnlinkInput{AllocationID: r.Matches.Allocations[0].ID})
	require.NoError(t, err)
	assert.Equal(t, banking.Unmatched, m.Transaction.State())
	assert.Nil(t, feeTxOf(d, tx.ID), "the fee goes with the payout")
	for _, a := range d.match.allocs {
		assert.NotEqual(t, fee.ID, a.TransactionID)
	}
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.deleted")
}

func TestFeeTransactionCannotBeChangedOnItsOwn(t *testing.T) {
	svc, d, tx, stripe := payoutSetup(t)
	_, err := svc.BookPayout(shopCtx(), tx.ID, bankingapp.PayoutInput{ProviderAccountID: stripe})
	require.NoError(t, err)
	fee := feeTxOf(d, tx.ID)

	m, err := svc.GetMatches(shopCtx(), fee.ID)
	require.NoError(t, err)
	_, err = svc.Unlink(shopCtx(), fee.ID, bankingapp.UnlinkInput{AllocationID: m.Allocations[0].ID})
	assert.ErrorIs(t, err, banking.ErrPayoutFeePart)
}
