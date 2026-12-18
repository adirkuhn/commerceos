//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The company-name repair lists the customers without a company name whose
// billing address has a company, and fills only those, in one statement.
func TestCustomerRepo_Integration_CompanyNamesFromBilling(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	repo := repositories.NewCustomerRepo(db)

	create := func(ctx context.Context, cs ...*customersDomain.Customer) {
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			for _, c := range cs {
				c.TenantID, c.DateCreated, c.DateModified = tenant.IDFromContext(ctx), time.Now(), time.Now()
				if err := repo.Create(ctx, c); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	buyer := &customersDomain.Customer{FirstName: "Jane", Email: "jane@example.com", Billing: customersDomain.Address{Company: " Example BV "}}
	second := &customersDomain.Customer{FirstName: "John", Billing: customersDomain.Address{Company: "Example Supplies"}}
	company := &customersDomain.Customer{Type: customersDomain.TypeCompany, CompanyName: "Example Holding", Billing: customersDomain.Address{Company: "Example BV"}}
	person := &customersDomain.Customer{FirstName: "Ana", Billing: customersDomain.Address{Company: "  "}}
	create(ctx, buyer, second, company, person)
	create(otherCtx, &customersDomain.Customer{FirstName: "Other", Billing: customersDomain.Address{Company: "Other BV"}})

	var listed, filled, again []customersDomain.CompanyNameCandidate
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		if listed, err = repo.ListCompanyNameCandidates(ctx); err != nil {
			return err
		}
		if filled, err = repo.UpdateCompanyNamesFromBilling(ctx, []string{buyer.ID, company.ID, person.ID}); err != nil {
			return err
		}
		again, err = repo.UpdateCompanyNamesFromBilling(ctx, []string{buyer.ID})
		return err
	}))

	require.Len(t, listed, 2, "only this tenant's customers without a company name and with a billing company")
	ids := []string{listed[0].ID, listed[1].ID}
	assert.ElementsMatch(t, []string{buyer.ID, second.ID}, ids)
	for _, c := range listed {
		if c.ID == buyer.ID {
			assert.Equal(t, "Jane", c.FirstName)
			assert.Equal(t, "jane@example.com", c.Email)
			assert.Equal(t, customersDomain.TypePrivate, c.Type)
			assert.Equal(t, " Example BV ", c.BillingCompany)
			assert.NotEmpty(t, c.ClientNumber)
		}
	}

	require.Len(t, filled, 1, "the company keeps its name; no billing company, nothing to fill")
	assert.Equal(t, buyer.ID, filled[0].ID)
	assert.Equal(t, "Example BV", filled[0].BillingCompany, "the company name it took, trimmed")
	assert.Empty(t, again, "filled once")

	var got *customersDomain.Customer
	var gotCompany *customersDomain.Customer
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		if got, err = repo.FindByID(ctx, buyer.ID); err != nil {
			return err
		}
		gotCompany, err = repo.FindByID(ctx, company.ID)
		return err
	}))
	assert.Equal(t, "Example BV", got.CompanyName)
	assert.Equal(t, customersDomain.TypePrivate, got.Type, "the type stays")
	assert.Equal(t, " Example BV ", got.Billing.Company, "the address line stays")
	assert.Equal(t, "Example Holding", gotCompany.CompanyName)
}
