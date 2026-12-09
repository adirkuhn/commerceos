package suppliers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/patch"
)

func TestUpdateSupplier_PaymentTermAndDefaultCategory(t *testing.T) {
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Beispiel GmbH"}}
	term, cat := 30, " acc-1 "

	s, err := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).Execute(context.Background(),
		appsuppliers.UpdateSupplierInput{ID: "supplier-1", Name: patch.Of("Beispiel GmbH"), PaymentTermDays: patch.Of(&term), DefaultLedgerAccountID: patch.Of(&cat)})

	require.NoError(t, err)
	assert.Equal(t, 30, *s.PaymentTermDays)
	assert.Equal(t, "acc-1", *s.DefaultLedgerAccountID)
}

func TestSupplierPaymentTerm_IsZeroTo365Days(t *testing.T) {
	bad := 366
	_, err := appsuppliers.NewCreateSupplierUseCase(newMockGormDB(t), &stubSupplierRepo{}, &eventrecordtest.Outbox{}).Execute(context.Background(),
		appsuppliers.CreateSupplierInput{Name: "x", PaymentTermDays: &bad})
	assert.ErrorIs(t, err, suppliersDomain.ErrInvalidPaymentTerm)

	neg := -1
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "s"}}
	_, err = appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).Execute(context.Background(),
		appsuppliers.UpdateSupplierInput{ID: "s", PaymentTermDays: patch.Of(&neg)})
	assert.ErrorIs(t, err, suppliersDomain.ErrInvalidPaymentTerm)
}
