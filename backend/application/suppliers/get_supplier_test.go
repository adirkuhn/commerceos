package suppliers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

func TestGetSupplier_returnsTheOne(t *testing.T) {
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Acme"}}
	uc := appsuppliers.NewGetSupplierUseCase(newMockGormDB(t), repo)

	s, err := uc.Execute(context.Background(), "supplier-1")

	require.NoError(t, err)
	require.Equal(t, "Acme", s.Name)
}

func TestGetSupplier_notFound(t *testing.T) {
	repo := &stubSupplierRepo{findErr: suppliersDomain.ErrSupplierNotFound}
	uc := appsuppliers.NewGetSupplierUseCase(newMockGormDB(t), repo)

	_, err := uc.Execute(context.Background(), "nope")

	require.ErrorIs(t, err, suppliersDomain.ErrSupplierNotFound)
}
