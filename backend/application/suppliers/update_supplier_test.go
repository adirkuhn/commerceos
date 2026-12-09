package suppliers_test

import (
	"context"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"testing"

	"github.com/stretchr/testify/require"

	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/patch"
)

func TestUpdateSupplier_updatesFields(t *testing.T) {
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Old Name"}}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{
		ID: "supplier-1", Name: patch.Of("New Name"), Status: patch.Of(suppliersDomain.SupplierStatusInactive),
	})

	require.NoError(t, err)
	require.Equal(t, "New Name", s.Name)
	require.Equal(t, suppliersDomain.SupplierStatusInactive, s.Status)
}

func TestUpdateSupplier_propagatesNotFound(t *testing.T) {
	repo := &stubSupplierRepo{findErr: suppliersDomain.ErrSupplierNotFound}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{ID: "missing"})

	require.ErrorIs(t, err, suppliersDomain.ErrSupplierNotFound)
}

// A partial update keeps every field the request left out.
func TestUpdateSupplier_keepsWhatIsLeftOut(t *testing.T) {
	term, cat, lead := 30, "acc-1", 14
	saved := &suppliersDomain.Supplier{
		ID: "supplier-1", Name: "Beispiel GmbH", Email: "orders@example.com", Phone: "+31 20 000 0000", Country: "DE",
		LeadTimeDays: &lead, PaymentTermDays: &term, DefaultLedgerAccountID: &cat, Status: suppliersDomain.SupplierStatusActive,
		Notes: "call first", Details: suppliersDomain.Details{City: "Berlin", IBAN: "NL91ABNA0417164300"},
	}
	want := *saved
	repo := &stubSupplierRepo{findResult: saved}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{ID: "supplier-1", Notes: patch.Of("ring the bell")})

	require.NoError(t, err)
	want.Notes = "ring the bell"
	want.UpdatedAt = s.UpdatedAt
	require.Equal(t, want, *s)
}

// An explicit null clears a field that may be empty.
func TestUpdateSupplier_nullClears(t *testing.T) {
	term, cat, lead := 30, "acc-1", 14
	repo := &stubSupplierRepo{findResult: &suppliersDomain.Supplier{
		ID: "supplier-1", Name: "Beispiel GmbH", LeadTimeDays: &lead, PaymentTermDays: &term, DefaultLedgerAccountID: &cat,
	}}
	uc := appsuppliers.NewUpdateSupplierUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), appsuppliers.UpdateSupplierInput{
		ID: "supplier-1", LeadTimeDays: patch.Of[*int](nil), PaymentTermDays: patch.Of[*int](nil), DefaultLedgerAccountID: patch.Of[*string](nil),
	})

	require.NoError(t, err)
	require.Nil(t, s.LeadTimeDays)
	require.Nil(t, s.PaymentTermDays)
	require.Nil(t, s.DefaultLedgerAccountID)
	require.Equal(t, "Beispiel GmbH", s.Name)
}
