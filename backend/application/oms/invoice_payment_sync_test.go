package oms_test

import (
	"context"
	"testing"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	invoicesDomain "github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubInvoiceGetter struct {
	inv *invoicesDomain.Invoice
	err error
}

func (s stubInvoiceGetter) Get(context.Context, string) (*invoicesDomain.Invoice, error) {
	return s.inv, s.err
}

type stubSettler struct{ paid, unpaid []string }

func (s *stubSettler) PaidByInvoice(_ context.Context, orderID, invoiceID, number string) error {
	s.paid = append(s.paid, orderID+"/"+invoiceID+"/"+number)
	return nil
}
func (s *stubSettler) UnpaidByInvoice(_ context.Context, orderID, invoiceID, number string) error {
	s.unpaid = append(s.unpaid, orderID+"/"+invoiceID+"/"+number)
	return nil
}

func orderInvoice() *invoicesDomain.Invoice {
	order := "order-1"
	return &invoicesDomain.Invoice{ID: "inv-1", Number: "2026-0001", SalesOrderID: &order}
}

func TestInvoicePaymentSync_fullyPaidInvoicePaysItsOrder(t *testing.T) {
	s := &stubSettler{}
	uc := appoms.NewInvoicePaymentSyncUseCase(newMockGormDB(t), stubInvoiceGetter{inv: orderInvoice()}, s)

	require.NoError(t, uc.PaymentRecorded(context.Background(), "inv-1", 0))
	assert.Equal(t, []string{"order-1/inv-1/2026-0001"}, s.paid)
}

func TestInvoicePaymentSync_partPaymentChangesNothing(t *testing.T) {
	s := &stubSettler{}
	uc := appoms.NewInvoicePaymentSyncUseCase(newMockGormDB(t), stubInvoiceGetter{inv: orderInvoice()}, s)

	require.NoError(t, uc.PaymentRecorded(context.Background(), "inv-1", 500))
	require.NoError(t, uc.PaymentDeleted(context.Background(), "inv-1", 0), "still paid in full by another payment")
	assert.Empty(t, s.paid)
	assert.Empty(t, s.unpaid)
}

func TestInvoicePaymentSync_deletedPaymentOpensTheOrderAgain(t *testing.T) {
	s := &stubSettler{}
	uc := appoms.NewInvoicePaymentSyncUseCase(newMockGormDB(t), stubInvoiceGetter{inv: orderInvoice()}, s)

	require.NoError(t, uc.PaymentDeleted(context.Background(), "inv-1", 1210))
	assert.Equal(t, []string{"order-1/inv-1/2026-0001"}, s.unpaid)
}

func TestInvoicePaymentSync_invoiceWithoutOrderOrGoneIsIgnored(t *testing.T) {
	s := &stubSettler{}
	uc := appoms.NewInvoicePaymentSyncUseCase(newMockGormDB(t), stubInvoiceGetter{inv: &invoicesDomain.Invoice{ID: "inv-1"}}, s)
	require.NoError(t, uc.PaymentRecorded(context.Background(), "inv-1", 0))

	uc = appoms.NewInvoicePaymentSyncUseCase(newMockGormDB(t), stubInvoiceGetter{err: invoicesDomain.ErrNotFound}, s)
	require.NoError(t, uc.PaymentRecorded(context.Background(), "inv-1", 0))
	assert.Empty(t, s.paid)
}
