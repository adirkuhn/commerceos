package banking_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
)

func ptr64(v int64) *int64 { return &v }

func TestSplitPayout(t *testing.T) {
	t.Run("the orders' gross less the payout is the fee kept, an estimate", func(t *testing.T) {
		s, err := banking.SplitPayout(10000, 3, 9700, nil)
		require.NoError(t, err)
		assert.Equal(t, banking.PayoutSplit{GrossMinor: 10000, FeeMinor: 300, NetMinor: 9700, Detail: banking.FeeEstimated}, s)
	})
	t.Run("a fee typed in sets the gross", func(t *testing.T) {
		s, err := banking.SplitPayout(10000, 3, 9700, ptr64(250))
		require.NoError(t, err)
		assert.Equal(t, banking.PayoutSplit{GrossMinor: 9950, FeeMinor: 250, NetMinor: 9700, Detail: banking.FeeTyped}, s)
	})
	t.Run("a typed fee of zero books the net alone", func(t *testing.T) {
		s, err := banking.SplitPayout(10000, 3, 9700, ptr64(0))
		require.NoError(t, err)
		assert.Equal(t, banking.PayoutSplit{GrossMinor: 9700, NetMinor: 9700, Detail: banking.FeeTyped}, s)
	})
	t.Run("no orders found means no fee detail: the net alone", func(t *testing.T) {
		s, err := banking.SplitPayout(0, 0, 9700, nil)
		require.NoError(t, err)
		assert.Equal(t, banking.PayoutSplit{GrossMinor: 9700, NetMinor: 9700, Detail: banking.FeeUnknown}, s)
	})
	t.Run("orders adding up to the payout or less leave no fee", func(t *testing.T) {
		s, err := banking.SplitPayout(9000, 2, 9700, nil)
		require.NoError(t, err)
		assert.Equal(t, banking.PayoutSplit{GrossMinor: 9700, NetMinor: 9700, Detail: banking.FeeUnknown}, s)
	})
	t.Run("a payout is money coming in", func(t *testing.T) {
		_, err := banking.SplitPayout(10000, 3, -9700, nil)
		assert.ErrorIs(t, err, banking.ErrPayoutNotIncoming)
	})
	t.Run("a typed fee is not negative", func(t *testing.T) {
		_, err := banking.SplitPayout(10000, 3, 9700, ptr64(-1))
		assert.ErrorIs(t, err, banking.ErrPayoutFee)
	})
}
