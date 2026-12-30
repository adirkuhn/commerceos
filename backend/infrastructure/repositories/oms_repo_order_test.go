package repositories

import (
	"testing"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// #393: every sort ends with the order's id, so orders with the same time
// (or name, total...) always come in the same order and a page never
// repeats or misses one.
func TestSalesOrderOrderClause_endsWithTheID(t *testing.T) {
	for _, tc := range []struct {
		filter omsDomain.ListSalesOrdersFilter
		want   string
	}{
		{omsDomain.ListSalesOrdersFilter{}, "occurred_at desc, id desc"},
		{omsDomain.ListSalesOrdersFilter{SortBy: omsDomain.SalesOrderSortOccurredAt, SortDir: omsDomain.SortAsc}, "occurred_at asc, id asc"},
		{omsDomain.ListSalesOrdersFilter{SortBy: omsDomain.SalesOrderSortDelivery, SortDir: omsDomain.SortAsc},
			"delivery_date asc NULLS LAST, delivery_slot_start asc, occurred_at asc, id asc"},
		{omsDomain.ListSalesOrdersFilter{SortBy: omsDomain.SalesOrderSortTotal}, "total_minor_units desc, id desc"},
		{omsDomain.ListSalesOrdersFilter{SortBy: omsDomain.SalesOrderSortCustomer, SortDir: omsDomain.SortAsc},
			"billing_last_name asc, billing_first_name asc, id asc"},
	} {
		assert.Equal(t, tc.want, salesOrderOrderClause(tc.filter))
	}
}
