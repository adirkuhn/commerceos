package oms

import "encoding/json"

// Payment activity types: the order was marked paid by hand, or its
// invoice was paid in full (or a payment on it deleted, so it is no longer
// paid). Metadata carries invoice_id and invoice_number for the invoice
// ones (see PaymentActivityMetadata).
const (
	ActivityTypeMarkedPaid      = "marked_paid"
	ActivityTypePaidByInvoice   = "paid_by_invoice"
	ActivityTypeUnpaidByInvoice = "unpaid_by_invoice"
	// ActivityTypePaymentRemoved: staff removed the order's payment, on
	// the order or by deleting its invoice payment (#282). Metadata names
	// the invoice whose payment went with it, if any.
	ActivityTypePaymentRemoved = "payment_removed"
)

type paymentActivityMetadata struct {
	InvoiceID     string `json:"invoice_id,omitempty"`
	InvoiceNumber string `json:"invoice_number,omitempty"`
}

// PaymentActivityMetadata is the Metadata of a payment activity.
func PaymentActivityMetadata(invoiceID, invoiceNumber string) []byte {
	b, _ := json.Marshal(paymentActivityMetadata{InvoiceID: invoiceID, InvoiceNumber: invoiceNumber})
	return b
}

// LastPaidByInvoice reports whether the order's latest payment activity
// (activities newest first) says the given invoice paid it -- so a payment
// deleted from that invoice may take the paid state back. An order paid by
// hand, by another invoice, or already reverted is left alone. The log is
// the record of why the order is paid; no column duplicates it.
func LastPaidByInvoice(activities []SalesOrderActivity, invoiceID string) bool {
	for _, a := range activities {
		switch a.ActivityType {
		case ActivityTypeMarkedPaid, ActivityTypeUnpaidByInvoice, ActivityTypePaymentRemoved:
			return false
		case ActivityTypePaidByInvoice:
			var m paymentActivityMetadata
			if json.Unmarshal(a.Metadata, &m) != nil {
				return false
			}
			return m.InvoiceID == invoiceID
		}
	}
	return false
}

// CanRevertInvoicePayment: the order is still processing and not yet on
// its way, so taking the invoice's payment back can return it to awaiting
// payment. Shipped, completed or refunded orders keep their status.
func (o SalesOrder) CanRevertInvoicePayment() bool {
	return o.Status == SalesOrderStatusProcessing && !o.Fulfilled && !o.Packed
}
