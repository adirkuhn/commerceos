package integrations

// Refunds through WooCommerce's own refund API (#295, part 2):
// POST /wc/v3/orders/{id}/refunds asks the order's payment gateway to pay
// the money back. CommerceOS owns the stock, so a refund never puts stock
// back in WooCommerce.

// WooRefundMetaKey is the refund meta field our refund id is sent in, and
// read back from: a refund without it was made in WooCommerce's admin.
const WooRefundMetaKey = "commerceos_refund_id"

// WooRefund is one refund of a Woo order as the store has it. Amount is
// the raw decimal string Woo reports (positive, VAT included).
// RefundedPayment says the gateway paid it back; false is a "manual"
// refund, only recorded in WooCommerce.
type WooRefund struct {
	ID              string
	Amount          string
	Reason          string
	OurRefundID     string
	RefundedPayment bool
}

// WooRefundInput is a refund to create. Amount is a decimal string with
// VAT included ("5.45"); OurRefundID goes in meta WooRefundMetaKey.
// LineItems are only sent when the refunded order line is known for
// certain; empty means a refund by amount only. PayThroughGateway asks the
// gateway to pay the money back (api_refund); false only records the
// refund in WooCommerce, moving no money. The adapter never restocks
// (api_restock).
type WooRefundInput struct {
	Amount            string
	Reason            string
	OurRefundID       string
	LineItems         []WooRefundLine
	PayThroughGateway bool
}

// WooRefundLine is the part of a refund taken from one Woo order line:
// LineID is Woo's id of the line, RefundTotal the amount without tax,
// RefundTax the tax per Woo tax rate (each amount above zero).
type WooRefundLine struct {
	LineID      int
	Quantity    int64
	RefundTotal string
	RefundTax   []WooRefundTax
}

// WooRefundTax is the tax refunded on one Woo tax rate.
type WooRefundTax struct {
	TaxRateID int
	Amount    string
}
