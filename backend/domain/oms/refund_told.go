package oms

// RefundTold is what a customer is told of their order's refunds once one
// is paid back (#342): what was paid back of the order so far, what is
// left of it and whether the whole order is refunded.
type RefundTold struct {
	RefundedMinorUnits  int64
	RemainingMinorUnits int64
	Full                bool
}

// Told is the refunds' RefundTold for an order of orderTotal: only the
// refunds paid back count, never one still open.
func (rs SalesOrderRefunds) Told(orderTotal int64) RefundTold {
	var paid int64
	for _, r := range rs {
		if r.State == RefundStatePaid {
			paid += r.AmountMinorUnits
		}
	}
	return RefundTold{
		RefundedMinorUnits:  paid,
		RemainingMinorUnits: max(orderTotal-paid, 0),
		Full:                orderTotal > 0 && paid >= orderTotal,
	}
}
