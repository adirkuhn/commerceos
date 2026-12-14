package deliveries_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func december() *fakeAssignmentRepo {
	return newFakeAssignmentRepo(
		deliveriesDomain.Assignment{SalesOrderID: "so-1", OrderNumber: "1001", CourierID: "c-1", ShippingMethod: "flat_rate", DeliveryDate: day("2026-12-05"), RecipientName: "Ana", RecipientCity: "Utrecht"},
		deliveriesDomain.Assignment{SalesOrderID: "so-2", OrderNumber: "1002", CourierID: "c-1", ShippingMethod: "own_van", DeliveryDate: day("2026-12-12"), DistanceMeters: intp(10_000)},
		deliveriesDomain.Assignment{SalesOrderID: "so-3", OrderNumber: "1003", CourierID: "c-1", ShippingMethod: "flat_rate", DeliveryDate: day("2027-01-02")},
		deliveriesDomain.Assignment{SalesOrderID: "so-4", OrderNumber: "1004", CourierID: "c-2", ShippingMethod: "flat_rate", DeliveryDate: day("2026-12-05")},
	)
}

func TestStatement_PricesTheCouriersDeliveriesInThePeriod(t *testing.T) {
	s := newPayouts(t, 1, map[string]string{"so-1": "p-1"})
	s.customers["so-2"] = "cust-2"

	st, err := s.uc().Statement(ctxAs(tenant.RoleCustomerUser), "c-1", day("2026-12-01"), day("2026-12-31"))

	require.NoError(t, err)
	require.Len(t, st.Lines, 2)
	assert.Equal(t, "p-1", st.Lines[0].PayoutID)
	assert.Equal(t, int64(700), st.Lines[1].AmountMinor)
	assert.Equal(t, "", st.Lines[0].CustomerID, "a guest order has no customer")
	assert.Equal(t, "cust-2", st.Lines[1].CustomerID)
	assert.Equal(t, deliveriesDomain.Totals{SubtotalMinor: 700, VATMinor: 147, TotalMinor: 847}, st.Unpaid)
}

func TestStatement_UnknownCourier(t *testing.T) {
	s := newPayouts(t, 1, nil)
	s.couriers = newFakeCourierRepo()

	_, err := s.uc().Statement(ctxAs(tenant.RoleCustomerUser), "c-1", day("2026-12-01"), day("2026-12-31"))

	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierNotFound))
}

func TestCreate_MakesAPaymentToPayForTheChosenDeliveries(t *testing.T) {
	s := newPayouts(t, 1, nil)

	p, err := s.uc().Create(ctxAs(tenant.RoleCustomerOwner), deliveries.CreatePayoutInput{
		CourierID: "c-1", From: day("2026-12-01"), To: day("2026-12-31"), SalesOrderIDs: []string{"so-1", "so-2"}, Note: "december",
	})

	require.NoError(t, err)
	require.Same(t, p, s.payouts.created)
	assert.Equal(t, deliveriesDomain.PayoutOpen, p.Status)
	assert.Equal(t, fixedNow, p.CreatedAt)
	assert.Equal(t, "Ana", p.Lines[0].RecipientName)
	assert.Equal(t, "Utrecht", p.Lines[0].RecipientCity)
	assert.Equal(t, deliveriesDomain.Totals{SubtotalMinor: 1200, VATMinor: 252, TotalMinor: 1452}, p.Totals)
	e, err := s.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "deliveries.payout.created", e.Subject)
	assert.EqualValues(t, 1452, e.Data()["total_minor"])
	assert.Equal(t, []any{"so-1", "so-2"}, e.Data()["sales_order_ids"])
}

func TestCreate_Refuses(t *testing.T) {
	cases := map[string]struct {
		ctxRole tenant.Role
		orders  []string
		paid    map[string]string
		want    error
	}{
		"not an admin":       {tenant.RoleCustomerUser, []string{"so-1"}, nil, deliveriesDomain.ErrCourierForbidden},
		"already on one":     {tenant.RoleCustomerAdmin, []string{"so-1"}, map[string]string{"so-1": "p-1"}, deliveriesDomain.ErrPayoutAlreadyPaid},
		"outside the period": {tenant.RoleCustomerAdmin, []string{"so-3"}, nil, deliveriesDomain.ErrPayoutOrderNotInPeriod},
		"another courier's":  {tenant.RoleCustomerAdmin, []string{"so-4"}, nil, deliveriesDomain.ErrPayoutOrderNotInPeriod},
		"nothing chosen":     {tenant.RoleCustomerAdmin, nil, nil, deliveriesDomain.ErrPayoutEmpty},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newPayouts(t, 1, tc.paid)

			_, err := s.uc().Create(ctxAs(tc.ctxRole), deliveries.CreatePayoutInput{CourierID: "c-1", From: day("2026-12-01"), To: day("2026-12-31"), SalesOrderIDs: tc.orders})

			assert.True(t, errors.Is(err, tc.want), "got %v", err)
			assert.Nil(t, s.payouts.created)
			assert.Empty(t, s.outbox.Events)
		})
	}
}

func TestMarkPaid_RecordsThePayment(t *testing.T) {
	s := newPayouts(t, 1, nil)
	s.payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1", Status: deliveriesDomain.PayoutOpen}

	p, err := s.uc().MarkPaid(ctxAs(tenant.RoleCustomerAdmin), "p-1", deliveriesDomain.MarkPaidInput{InvoiceReference: "INV-12", PaidOn: day("2026-12-08")})

	require.NoError(t, err)
	assert.Same(t, p, s.payouts.markPaid)
	assert.Equal(t, deliveriesDomain.PayoutPaid, p.Status)
	assert.Equal(t, day("2026-12-08"), *p.PaidOn)
	e, err := s.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "deliveries.payout.paid", e.Subject)
	assert.Equal(t, "INV-12", e.Changes()["invoice_reference"][1])
	assert.Equal(t, "2026-12-08", e.Changes()["paid_on"][1])
}

func TestMarkPaid_Refuses(t *testing.T) {
	cases := map[string]struct {
		role   tenant.Role
		id     string
		status deliveriesDomain.PayoutStatus
		paidOn time.Time
		want   error
	}{
		"not an admin":       {tenant.RoleCustomerUser, "p-1", deliveriesDomain.PayoutOpen, day("2026-12-08"), deliveriesDomain.ErrCourierForbidden},
		"unknown":            {tenant.RoleCustomerAdmin, "p-x", deliveriesDomain.PayoutOpen, day("2026-12-08"), deliveriesDomain.ErrPayoutNotFound},
		"already paid":       {tenant.RoleCustomerAdmin, "p-1", deliveriesDomain.PayoutPaid, day("2026-12-08"), deliveriesDomain.ErrPayoutNotOpen},
		"no day it was paid": {tenant.RoleCustomerAdmin, "p-1", deliveriesDomain.PayoutOpen, time.Time{}, deliveriesDomain.ErrPayoutPaidOnRequired},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newPayouts(t, 1, nil)
			s.payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1", Status: tc.status}

			_, err := s.uc().MarkPaid(ctxAs(tc.role), tc.id, deliveriesDomain.MarkPaidInput{PaidOn: tc.paidOn})

			assert.True(t, errors.Is(err, tc.want), "got %v", err)
			assert.Nil(t, s.payouts.markPaid)
			assert.Empty(t, s.outbox.Events)
		})
	}
}

func TestVoid_FreesThePayout(t *testing.T) {
	s := newPayouts(t, 2, nil)
	s.payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1", Status: deliveriesDomain.PayoutOpen}
	uc := s.uc()

	p, err := uc.Void(ctxAs(tenant.RoleCustomerOwner), "p-1")

	require.NoError(t, err)
	assert.Equal(t, deliveriesDomain.PayoutVoided, p.Status)
	assert.Same(t, p, s.payouts.voided)
	assert.Equal(t, []string{"deliveries.payout.voided"}, s.outbox.Subjects())

	_, err = uc.Void(ctxAs(tenant.RoleCustomerOwner), "p-1")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutAlreadyVoided))
	_, err = uc.Void(ctxAs(tenant.RoleCustomerUser), "p-1")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierForbidden))
}
