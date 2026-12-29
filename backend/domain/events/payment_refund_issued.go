package events

// PaymentRefundIssued is raised once a refund of an order is paid back:
// by its route (Stripe, Revolut, WooCommerce), matched by staff to one
// the route made, or marked paid by hand (application/oms). It carries a
// value snapshot -- the refund, and what the order's refunds add up to
// now -- since what the customer is told is what was true then (#342).
type PaymentRefundIssued struct {
	Base
	TenantID         string `json:"tenant_id"`
	SalesOrderID     string `json:"sales_order_id"`
	RefundID         string `json:"refund_id"`
	LineItemID       string `json:"line_item_id"`
	SKUID            string `json:"sku_id"`
	ItemName         string `json:"item_name"`
	Quantity         int64  `json:"quantity"`
	AmountMinorUnits int64  `json:"amount_minor_units"`
	CurrencyCode     string `json:"currency_code"`
	// RefundedTotalMinorUnits is every refund of the order paid back so
	// far, this one included; RemainingMinorUnits what is left of the
	// order; Full that the whole order is refunded.
	RefundedTotalMinorUnits int64 `json:"refunded_total_minor_units"`
	RemainingMinorUnits     int64 `json:"remaining_minor_units"`
	Full                    bool  `json:"full"`
}

func (PaymentRefundIssued) EventName() string { return "payments.refund.issued" }
