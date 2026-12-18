package customers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// A customer's VAT number is stored normalised however it is typed, so
// it compares as one number with the same number written another way.

func TestCreateCustomer_storesTheVATNumberNormalised(t *testing.T) {
	repo := &stubCustomerRepo{}
	uc := appcustomers.NewCreateCustomerUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	c, err := uc.Execute(context.Background(), appcustomers.CreateCustomerInput{
		Type: customersDomain.TypeCompany, CompanyName: "Example Shop B.V.", VATNumber: " nl 1234.56.789.b01 "})

	require.NoError(t, err)
	assert.Equal(t, "NL123456789B01", c.VATNumber)
}

func TestUpdateCustomer_storesTheVATNumberNormalised(t *testing.T) {
	repo := &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c1", Type: customersDomain.TypeCompany, CompanyName: "Example Shop B.V."}}
	uc := appcustomers.NewUpdateCustomerUseCase(newMockGormDB(t), repo, &memShippingRepo{}, &eventrecordtest.Outbox{})

	vat := "NL 1234.56.789.B01"
	c, err := uc.Execute(context.Background(), appcustomers.UpdateCustomerInput{ID: "c1", VATNumber: &vat})

	require.NoError(t, err)
	assert.Equal(t, "NL123456789B01", c.VATNumber)
	require.Len(t, repo.updated, 1)
	assert.Equal(t, "NL123456789B01", repo.updated[0].VATNumber)
}
