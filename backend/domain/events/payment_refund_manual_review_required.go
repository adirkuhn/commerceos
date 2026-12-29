package events

// PaymentRefundManualReviewRequired is raised when a refund of an order
// waits for staff to pay it by hand: its route cannot (no route, the
// route refused, a recheck found it refused) or the shop chose so. The
// order's NeedsManualRefundReview flag is set in the same transaction.
type PaymentRefundManualReviewRequired struct {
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
}

func (PaymentRefundManualReviewRequired) EventName() string {
	return "payments.refund.manual_review_required"
}
