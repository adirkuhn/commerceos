package customers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

// #374: an order number names the order's customer; none for a guest
// order or an order not here.
func TestOrderCustomers(t *testing.T) {
	id := "c-2"
	o := customerhandler.OrderCustomers{Orders: ordersByNumber{"1001": {CustomerID: &id}, "1002": {}}}
	ctx := context.Background()
	for number, want := range map[string]string{"1001": "c-2", "1002": "", "9999": ""} {
		got, err := o.CustomerOfOrder(ctx, number)
		require.NoError(t, err, number)
		assert.Equal(t, want, got, number)
	}
	_, err := o.CustomerOfOrder(ctx, "boom")
	assert.ErrorContains(t, err, "db down")
}
