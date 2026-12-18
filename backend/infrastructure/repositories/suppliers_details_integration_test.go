//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestSupplierRepo_Integration_DetailsRoundTrip(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewSupplierRepo(db)
	details := suppliersDomain.Details{
		Address1: "Hoofdstraat 1", Address2: "Unit 2", Postcode: "1234 AB", City: "Utrecht",
		VATNumber: "NL123456782B01", KVKNumber: "12345678", IBAN: "NL91ABNA0417164300", BIC: "ABNANL2A",
	}
	s := &suppliersDomain.Supplier{Name: "Crème Supplies", Status: suppliersDomain.SupplierStatusActive, Details: details}

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s.TenantID, s.CreatedAt, s.UpdatedAt = tenant.IDFromContext(ctx), time.Now(), time.Now()
		require.NoError(t, repo.Create(ctx, s))
		found, err := repo.FindByID(ctx, s.ID)
		require.NoError(t, err)
		assert.Equal(t, details, found.Details)

		found.Details = suppliersDomain.Details{City: "Delft"}
		require.NoError(t, repo.Update(ctx, found))
		again, err := repo.FindByID(ctx, s.ID)
		require.NoError(t, err)
		assert.Equal(t, suppliersDomain.Details{City: "Delft"}, again.Details)

		list, err := repo.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "Delft", list[0].Details.City)
		return nil
	})
	require.NoError(t, err)
}
