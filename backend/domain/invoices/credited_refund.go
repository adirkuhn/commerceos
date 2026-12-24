package invoices

import "time"

// CreditedRefund is a refund of a sales order (domain/oms) a credit note
// credits (#295): recorded after the order's invoice was issued, so not in
// it. The money paid back is a negative payment on that invoice, never on
// the credit note (ErrPaymentOnCreditNote): PaidOn says when it was paid
// back (nil while the customer is still owed it), InvoicePaymentID the
// payment on the invoice that records it, if any.
type CreditedRefund struct {
	ID               string
	SalesOrderID     string
	OrderNumber      string
	ItemName         string
	Quantity         int64
	AmountMinor      int64
	Currency         string
	PaidOn           *time.Time
	InvoicePaymentID *string
}

// PaidBack reports whether the customer was paid back.
func (r CreditedRefund) PaidBack() bool { return r.PaidOn != nil }
