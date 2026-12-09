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

func TestCreateSupplier_savesDetailsNormalized(t *testing.T) {
	uc := appsuppliers.NewCreateSupplierUseCase(newMockGormDB(t), &stubSupplierRepo{}, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), appsuppliers.CreateSupplierInput{
		Name: "Crème Supplies", Details: suppliersDomain.Details{City: " Utrecht ", IBAN: "nl91 abna 0417 1643 00"},
	})

	require.NoError(t, err)
	assert.Equal(t, "Utrecht", s.Details.City)
	assert.Equal(t, "NL91ABNA0417164300", s.Details.IBAN)
}

func TestCreateSupplier_rejectsBadDetails(t *testing.T) {
	repo := &stubSupplierRepo{}
	uc := appsuppliers.NewCreateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), appsuppliers.CreateSupplierInput{
		Name: "Crème Supplies", Details: suppliersDomain.Details{BIC: "BAD"},
	})

	assert.ErrorIs(t, err, suppliersDomain.ErrInvalidBIC)
}

func TestUpdateSupplier_keepsDetailsNotSent(t *testing.T) {
	kept := suppliersDomain.Details{VATNumber: "NL123456782B01", IBAN: "NL91ABNA0417164300"}
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Crème Supplies", Details: kept}}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{ID: "supplier-1", Name: patch.Of("Crème Supplies")})

	require.NoError(t, err)
	assert.Equal(t, kept, s.Details)
}

func TestUpdateSupplier_replacesDetailsWhenSent(t *testing.T) {
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Crème Supplies"}}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{
		ID: "supplier-1", Name: patch.Of("Crème Supplies"), Details: patch.Of(suppliersDomain.Details{KVKNumber: " 12345678 "}),
	})

	require.NoError(t, err)
	assert.Equal(t, suppliersDomain.Details{KVKNumber: "12345678"}, s.Details)
}

func TestUpdateSupplier_rejectsBadDetails(t *testing.T) {
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Crème Supplies"}}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{
		ID: "supplier-1", Name: patch.Of("Crème Supplies"), Details: patch.Of(suppliersDomain.Details{IBAN: "NL00"}),
	})

	assert.ErrorIs(t, err, suppliersDomain.ErrInvalidIBAN)
}

// The bank account is named, never valued, in the event.
func TestUpdateSupplier_RecordsDetailChanges(t *testing.T) {
	outbox := &eventrecordtest.Outbox{}
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Crème Supplies"}}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, outbox)

	_, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{
		ID: "supplier-1", Name: patch.Of("Crème Supplies"),
		Details: patch.Of(suppliersDomain.Details{City: "Utrecht", VATNumber: "NL123456782B01", IBAN: "NL91ABNA0417164300"}),
	})

	require.NoError(t, err)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, [2]any{"", "Utrecht"}, e.Changes()["city"])
	assert.Equal(t, [2]any{"", "NL123456782B01"}, e.Changes()["vat_number"])
	assert.NotContains(t, e.Changes(), "iban")
	assert.Equal(t, map[string]any{"changed_fields": []any{"iban"}}, e.Data())
	assert.NotContains(t, e.Payload, "NL91ABNA0417164300")
}
