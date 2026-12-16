package invoices

import "github.com/adirkuhn/commerceos/domain/errs"

// ErrOrderPaymentDiffers: an order's paid total and its invoice's total
// differ by more than rounding, so the order's payment is not recorded on
// it by itself.
var ErrOrderPaymentDiffers = errs.New("INVOICE_ORDER_PAYMENT_DIFFERS",
	"the order was paid a different amount than the invoice comes to; record the payment by hand")

// ErrOrderNotPaid: the invoice's order was not paid at checkout, so there
// is no order payment to record.
var ErrOrderNotPaid = errs.New("INVOICE_ORDER_NOT_PAID", "the order of this invoice was not paid at checkout")
