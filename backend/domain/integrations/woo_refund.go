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
// certain; empty means a refund by amount only. The adapter always asks
// the gateway to pay (api_refund) and never restocks (api_restock).
type WooRefundInput struct {
	Amount      string
	Reason      string
	OurRefundID string
	LineItems   []WooRefundLine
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

// wooOfflineGateways are WooCommerce's own payment methods that take the
// money outside the shop: bank transfer, cheque, cash on delivery. Their
// refunds can't go through the gateway; staff pay them back by hand.
var wooOfflineGateways = map[string]bool{
	"bacs":   true,
	"cheque": true,
	"cod":    true,
}

// WooPaidOnline says whether a Woo order was paid through an online
// payment gateway, so WooCommerce can refund it through that gateway:
// it was paid (Woo set its date paid), by a payment method that is not
// one of WooCommerce's offline ones. A gateway that can't refund after
// all answers so, and the refund goes to the list.
func WooPaidOnline(paymentMethod string, paid bool) bool {
	return paid && paymentMethod != "" && !wooOfflineGateways[paymentMethod]
}
