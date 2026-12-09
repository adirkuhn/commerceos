package oms

import (
	"context"
	"errors"
	"fmt"

	invoicesDomain "github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type invoiceGetter interface {
	Get(ctx context.Context, id string) (*invoicesDomain.Invoice, error)
}

type orderPaymentSettler interface {
	PaidByInvoice(ctx context.Context, salesOrderID, invoiceID, invoiceNumber string) error
	UnpaidByInvoice(ctx context.Context, salesOrderID, invoiceID, invoiceNumber string) error
}

// InvoicePaymentSyncUseCase keeps an order's paid state in step with the
// invoice made from it: a payment that leaves the invoice with nothing to
// pay marks the order paid; a deleted payment that opens the invoice again
// takes that back (SalesOrderPaymentUseCase decides when either applies).
// Invoices without an order, and a gone invoice, are left alone.
type InvoicePaymentSyncUseCase struct {
	db       *gorm.DB
	invoices invoiceGetter
	orders   orderPaymentSettler
}

func NewInvoicePaymentSyncUseCase(db *gorm.DB, invoices invoiceGetter, orders orderPaymentSettler) *InvoicePaymentSyncUseCase {
	return &InvoicePaymentSyncUseCase{db: db, invoices: invoices, orders: orders}
}

// PaymentRecorded handles invoices.payment.recorded; balance is what is
// left to pay on the invoice afterwards.
func (uc *InvoicePaymentSyncUseCase) PaymentRecorded(ctx context.Context, invoiceID string, balanceMinor int64) error {
	if balanceMinor > 0 {
		return nil
	}
	orderID, number, err := uc.orderOf(ctx, invoiceID)
	if err != nil || orderID == "" {
		return err
	}
	return uc.orders.PaidByInvoice(ctx, orderID, invoiceID, number)
}

// PaymentDeleted handles invoices.payment.deleted.
func (uc *InvoicePaymentSyncUseCase) PaymentDeleted(ctx context.Context, invoiceID string, balanceMinor int64) error {
	if balanceMinor <= 0 {
		return nil
	}
	orderID, number, err := uc.orderOf(ctx, invoiceID)
	if err != nil || orderID == "" {
		return err
	}
	return uc.orders.UnpaidByInvoice(ctx, orderID, invoiceID, number)
}

func (uc *InvoicePaymentSyncUseCase) orderOf(ctx context.Context, invoiceID string) (string, string, error) {
	var orderID, number string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		inv, err := uc.invoices.Get(ctx, invoiceID)
		if errors.Is(err, invoicesDomain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if inv.SalesOrderID != nil {
			orderID, number = *inv.SalesOrderID, inv.Number
		}
		return nil
	})
	if err != nil {
		return "", "", fmt.Errorf("invoicePaymentSync: %w", err)
	}
	return orderID, number, nil
}
