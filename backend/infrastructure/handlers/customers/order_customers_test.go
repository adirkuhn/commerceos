package customers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
)

type ordersByNumber map[string]*omsDomain.SalesOrder

func (o ordersByNumber) FindByNumber(_ context.Context, number string) (*omsDomain.SalesOrder, error) {
	if number == "boom" {
		return nil, errors.New("db down")
	}
	return o[number], nil
}

// #374: an order number names the order and its customer; a guest order
// none, an order not here no order (#384).
func TestOrderCustomers(t *testing.T) {
	id := "c-2"
	o := customerhandler.OrderCustomers{Orders: ordersByNumber{"1001": {ID: "so-1", CustomerID: &id}, "1002": {ID: "so-2"}}}
	ctx := context.Background()
	for number, want := range map[string]*appcustomers.OrderOwner{
		"1001": {OrderID: "so-1", CustomerID: "c-2"}, "1002": {OrderID: "so-2"}, "9999": nil,
	} {
		got, err := o.OwnerOfOrder(ctx, number)
		require.NoError(t, err, number)
		assert.Equal(t, want, got, number)
	}
	_, err := o.OwnerOfOrder(ctx, "boom")
	assert.ErrorContains(t, err, "db down")
}
