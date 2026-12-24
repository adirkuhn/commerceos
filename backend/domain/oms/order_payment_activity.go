package oms

import (
	"encoding/json"
	"time"
)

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
	// ActivityTypeRefundPaid: staff marked a refund of the order paid back
	// (#295). Metadata: refund_id, item_name, amount_minor_units,
	// currency_code, paid_on, reference.
	ActivityTypeRefundPaid = "refund_paid"
)

type paymentActivityMetadata struct {
	InvoiceID     string `json:"invoice_id,omitempty"`
	InvoiceNumber string `json:"invoice_number,omitempty"`
	// PreviousStatus and RemovedAt are a payment_removed's: the status the
	// order had before (only when the removal changed it) and when the
	// removal wrote the order (its updated_at).
	PreviousStatus SalesOrderStatus `json:"previous_status,omitempty"`
	RemovedAt      *time.Time       `json:"removed_at,omitempty"`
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

// PaymentRemovedMetadata is a payment_removed activity's Metadata: the
// invoice whose payment went with it (if any), the status the removal
// moved the order away from ("" when it kept its status) and when it wrote
// the order (see StatusWhenPaid).
func PaymentRemovedMetadata(invoiceID, invoiceNumber string, previous SalesOrderStatus, at time.Time) []byte {
	b, _ := json.Marshal(paymentActivityMetadata{InvoiceID: invoiceID, InvoiceNumber: invoiceNumber, PreviousStatus: previous, RemovedAt: &at})
	return b
}

// StatusWhenPaid is the status marking the order paid gives it (activities
// newest first): processing, unless its payment was removed from a
// shipped or completed order (#282) and nothing changed since -- the
// order's latest payment activity is that payment_removed, it still has
// the awaiting payment status the removal gave it, and it was not written
// after the removal (staff changing its status, or anything else, keeps
// what they did). The order then gets its status back.
func (o SalesOrder) StatusWhenPaid(activities []SalesOrderActivity) SalesOrderStatus {
	for _, a := range activities {
		switch a.ActivityType {
		case ActivityTypeMarkedPaid, ActivityTypePaidByInvoice, ActivityTypeUnpaidByInvoice:
			return SalesOrderStatusProcessing
		case ActivityTypePaymentRemoved:
			var m paymentActivityMetadata
			if json.Unmarshal(a.Metadata, &m) != nil || m.RemovedAt == nil {
				return SalesOrderStatusProcessing
			}
			switch {
			case m.PreviousStatus != SalesOrderStatusShipped && m.PreviousStatus != SalesOrderStatusCompleted,
				o.Status != SalesOrderStatusAwaitingPayment, o.UpdatedAt.After(*m.RemovedAt):
				return SalesOrderStatusProcessing
			}
			return m.PreviousStatus
		}
	}
	return SalesOrderStatusProcessing
}
