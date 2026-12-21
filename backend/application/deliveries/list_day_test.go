package deliveries_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var dec12 = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

type fakeOrderLister struct {
	got    []appoms.ListSalesOrdersInput
	orders []omsDomain.SalesOrder
	err    error
}

func (f *fakeOrderLister) Execute(_ context.Context, in appoms.ListSalesOrdersInput) (*appoms.ListSalesOrdersResult, error) {
	f.got = append(f.got, in)
	if f.err != nil {
		return nil, f.err
	}
	start := (in.Page - 1) * in.PerPage
	if start >= len(f.orders) {
		return &appoms.ListSalesOrdersResult{Total: int64(len(f.orders))}, nil
	}
	end := min(start+in.PerPage, len(f.orders))
	return &appoms.ListSalesOrdersResult{SalesOrders: f.orders[start:end], Total: int64(len(f.orders))}, nil
}

type fakeLineItems map[string][]omsDomain.SalesOrderLineItem

func (f fakeLineItems) Execute(_ context.Context, id string) (*appoms.GetSalesOrderResult, error) {
	return &appoms.GetSalesOrderResult{LineItems: f[id]}, nil
}

type fakeCategories struct {
	byProduct map[string]string
	parents   map[string]string
}

func (f fakeCategories) ProductCategories(_ context.Context, productIDs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range productIDs {
		if c, ok := f.byProduct[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}

func (f fakeCategories) CategoryParents(context.Context) (map[string]string, error) { return f.parents, nil }

type fakeSettingsSource struct{ s *deliveriesDomain.Settings }

func (f fakeSettingsSource) Execute(context.Context) (*deliveriesDomain.Settings, error) { return f.s, nil }

func booked(id, number, slotStart string) omsDomain.SalesOrder {
	o := omsDomain.SalesOrder{ID: id, Number: number}
	o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: dec12, Slot: omsDomain.DeliverySlot{Start: slotStart, End: "22:00"}})
	return o
}

func strp(s string) *string { return &s }

func TestListDay_StopsInDrivingOrderWithColdChainMarked(t *testing.T) {
	orders := &fakeOrderLister{orders: []omsDomain.SalesOrder{booked("so-2", "1002", "14:00"), booked("so-1", "1001", "09:00")}}
	lines := fakeLineItems{
		"so-1": {{Name: "Pão de queijo 1kg", SKUID: strp("sku-pdq"), SKUCode: "PDQ", Quantity: 2, ProductID: strp("p-frozen")}, {Name: "Guaraná", Quantity: 6, ProductID: strp("p-dry")}},
		"so-2": {{Name: "Coxinha", Quantity: 1, ProductID: strp("p-frozen-sub")}, {Name: "Free line", Quantity: 1}},
	}
	settings := deliveriesDomain.NewSettings("tenant-1", nil, []string{"cat-frozen"})
	cats := fakeCategories{
		byProduct: map[string]string{"p-frozen": "cat-frozen", "p-dry": "cat-drinks", "p-frozen-sub": "cat-frozen-snacks"},
		parents:   map[string]string{"cat-frozen-snacks": "cat-frozen"},
	}
	uc := deliveries.NewListDayUseCase(orders, lines, cats, fakeSettingsSource{s: &settings})

	day, err := uc.Execute(ctxAs(tenant.RoleCustomerUser), dec12)

	require.NoError(t, err)
	require.Len(t, orders.got, 1)
	assert.Equal(t, &omsDomain.DeliveryRunFilter{
		Date: dec12, Status: deliveriesDomain.DeliverableStatuses(), AssignedStatus: deliveriesDomain.AssignedDeliverableStatuses(),
	}, orders.got[0].DeliveryRun, "booked for the day or assigned to a courier for it, in one list")
	assert.Nil(t, orders.got[0].DeliveryFrom)
	assert.Empty(t, orders.got[0].Status)
	require.Len(t, day.Stops, 2)
	assert.Equal(t, "1001", day.Stops[0].Order.Number, "09:00 drives first")
	assert.Equal(t, []deliveriesDomain.StopLine{
		{Name: "Pão de queijo 1kg", SKUID: strp("sku-pdq"), SKUCode: "PDQ", Quantity: 2, ColdChain: true},
		{Name: "Guaraná", Quantity: 6},
	}, day.Stops[0].Lines)
	assert.True(t, day.Stops[1].Lines[0].ColdChain, "a subcategory of a cold-chain category is cold chain")
	assert.False(t, day.Stops[1].Lines[1].ColdChain, "a line with no product is never cold chain")
}

func TestListDay_ReadsEveryPage(t *testing.T) {
	many := make([]omsDomain.SalesOrder, 0, 250)
	for i := range 250 {
		many = append(many, booked("so-"+string(rune('a'+i%26))+time.Duration(i).String(), "n", "09:00"))
	}
	orders := &fakeOrderLister{orders: many}
	uc := deliveries.NewListDayUseCase(orders, fakeLineItems{}, fakeCategories{}, fakeSettingsSource{})

	day, err := uc.Execute(ctxAs(tenant.RoleCustomerUser), dec12)

	require.NoError(t, err)
	assert.Len(t, day.Stops, 250)
	assert.Len(t, orders.got, 2)
}

func TestListDay_OrderListErrorIsReturned(t *testing.T) {
	uc := deliveries.NewListDayUseCase(&fakeOrderLister{err: errors.New("db down")}, fakeLineItems{}, fakeCategories{}, fakeSettingsSource{})

	_, err := uc.Execute(ctxAs(tenant.RoleCustomerUser), dec12)

	assert.Error(t, err)
}

func TestListDay_AnAssignedOrderWithoutAnAppointmentComesAfterTheSlottedOnes(t *testing.T) {
	assigned := omsDomain.SalesOrder{ID: "so-0", Number: "1000", Status: omsDomain.SalesOrderStatusAwaitingPayment}
	orders := &fakeOrderLister{orders: []omsDomain.SalesOrder{assigned, booked("so-1", "1001", "14:00")}}
	uc := deliveries.NewListDayUseCase(orders, fakeLineItems{}, fakeCategories{}, fakeSettingsSource{})

	day, err := uc.Execute(ctxAs(tenant.RoleCustomerUser), dec12)

	require.NoError(t, err)
	require.Len(t, day.Stops, 2)
	assert.Equal(t, "so-1", day.Stops[0].Order.ID, "the slotted stop first")
	assert.Equal(t, "so-0", day.Stops[1].Order.ID, "no appointment: listed, after the slotted ones")
}
