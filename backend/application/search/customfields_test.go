package search_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appsearch "github.com/adirkuhn/commerceos/application/search"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/customfields"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

type fieldHits map[customfields.Entity][]string

func (f fieldHits) SearchText(_ context.Context, e customfields.Entity, _ string, _ int) ([]string, error) {
	return f[e], nil
}

type byIDCustomers struct{ stubCustomerRepo }

func (r *byIDCustomers) FindByID(_ context.Context, id string) (*customersDomain.Customer, error) {
	return &customersDomain.Customer{ID: id, FirstName: "Jan"}, nil
}

type byIDSuppliers struct{ stubSupplierRepo }

func (r *byIDSuppliers) FindByID(_ context.Context, id string) (*suppliersDomain.Supplier, error) {
	return &suppliersDomain.Supplier{ID: id, Name: "Beispiel GmbH"}, nil
}

func TestGlobalSearch_findsContactsByTheirCustomFields(t *testing.T) {
	customers := &byIDCustomers{stubCustomerRepo{searchFn: func(context.Context, string, int) ([]customersDomain.Customer, error) {
		return []customersDomain.Customer{{ID: "cust-1"}}, nil
	}}}
	suppliers := &byIDSuppliers{stubSupplierRepo{searchFn: func(context.Context, string, int) ([]suppliersDomain.Supplier, error) {
		return nil, nil
	}}}
	products := &stubProductRepo{listFn: func(context.Context, pmsDomain.ProductFilter) ([]pmsDomain.Product, int64, error) { return nil, 0, nil }}
	orders := &stubSalesOrderRepo{searchFn: func(context.Context, string, int) ([]omsDomain.SalesOrder, error) { return nil, nil }}

	uc := appsearch.NewGlobalSearchUseCase(newMockGormDB(t), products, suppliers, customers, orders).
		WithCustomFields(fieldHits{customfields.Customer: {"cust-1", "cust-2"}, customfields.Supplier: {"sup-9"}})
	result, err := uc.Execute(context.Background(), "PO-17", 0)

	require.NoError(t, err)
	require.Len(t, result.Customers, 2, "the one found by name is not listed twice")
	assert.Equal(t, "cust-2", result.Customers[1].ID)
	require.Len(t, result.Suppliers, 1)
	assert.Equal(t, "sup-9", result.Suppliers[0].ID)
}
