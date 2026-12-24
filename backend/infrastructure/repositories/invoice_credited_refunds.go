package repositories

import (
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// creditedRefundsOf reads, for each of the credit notes, the order refunds
// it credits (#295), oldest first.
func (r *InvoiceRepo) creditedRefundsOf(tx *gorm.DB, creditNoteIDs []string) (map[string][]invoices.CreditedRefund, error) {
	out := map[string][]invoices.CreditedRefund{}
	if len(creditNoteIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		ID, CreditNoteID, SalesOrderID, OrderNumber, ItemName, CurrencyCode string
		Quantity, AmountMinorUnits                                          int64
		PaidOn                                                              *time.Time
		InvoicePaymentID                                                    *string
	}
	if err := tx.Raw(`SELECT sr.id, sr.credit_note_id, sr.sales_order_id, o.number AS order_number, sr.item_name, sr.currency_code,
			sr.quantity, sr.amount_minor_units, sr.paid_on, sr.invoice_payment_id
		FROM sales_order_refunds sr JOIN sales_orders o ON o.id = sr.sales_order_id AND o.tenant_id = sr.tenant_id
		WHERE sr.credit_note_id IN ? ORDER BY sr.created_at, sr.id`, creditNoteIDs).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo credited refunds: %w", err)
	}
	for _, x := range rows {
		out[x.CreditNoteID] = append(out[x.CreditNoteID], invoices.CreditedRefund{
			ID: x.ID, SalesOrderID: x.SalesOrderID, OrderNumber: x.OrderNumber, ItemName: x.ItemName,
			Quantity: x.Quantity, AmountMinor: x.AmountMinorUnits, Currency: x.CurrencyCode,
			PaidOn: utcDate(x.PaidOn), InvoicePaymentID: x.InvoicePaymentID,
		})
	}
	return out, nil
}
