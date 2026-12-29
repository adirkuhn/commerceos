package oms

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRefundsTold(t *testing.T) {
	paid := func(amount int64) SalesOrderRefund {
		return SalesOrderRefund{State: RefundStatePaid, AmountMinorUnits: amount}
	}
	open := SalesOrderRefund{State: RefundStateOpen, AmountMinorUnits: 900}

	t.Run("a partial refund leaves the rest of the order", func(t *testing.T) {
		assert.Equal(t, RefundTold{RefundedMinorUnits: 499, RemainingMinorUnits: 1501}, SalesOrderRefunds{paid(499), open}.Told(2000))
	})
	t.Run("two partial refunds add up", func(t *testing.T) {
		assert.Equal(t, RefundTold{RefundedMinorUnits: 1000, RemainingMinorUnits: 1000}, SalesOrderRefunds{paid(400), paid(600)}.Told(2000))
	})
	t.Run("everything paid back is a full refund", func(t *testing.T) {
		assert.Equal(t, RefundTold{RefundedMinorUnits: 2000, Full: true}, SalesOrderRefunds{paid(1500), paid(500)}.Told(2000))
	})
	t.Run("an order without a total is never full", func(t *testing.T) {
		assert.False(t, SalesOrderRefunds{paid(100)}.Told(0).Full)
	})
}
