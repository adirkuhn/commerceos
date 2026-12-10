package deliveries_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func december() *fakeAssignmentRepo {
	return newFakeAssignmentRepo(
		deliveriesDomain.Assignment{SalesOrderID: "so-1", OrderNumber: "1001", CourierID: "c-1", ShippingMethod: "flat_rate", DeliveryDate: day("2026-12-05")},
		deliveriesDomain.Assignment{SalesOrderID: "so-2", OrderNumber: "1002", CourierID: "c-1", ShippingMethod: "own_van", DeliveryDate: day("2026-12-12"), DistanceMeters: intp(10_000)},
		deliveriesDomain.Assignment{SalesOrderID: "so-3", OrderNumber: "1003", CourierID: "c-1", ShippingMethod: "flat_rate", DeliveryDate: day("2027-01-02")},
		deliveriesDomain.Assignment{SalesOrderID: "so-4", OrderNumber: "1004", CourierID: "c-2", ShippingMethod: "flat_rate", DeliveryDate: day("2026-12-05")},
	)
}

func TestStatement_PricesTheCouriersDeliveriesInThePeriod(t *testing.T) {
	uc := deliveries.NewPayoutsUseCase(newMockGormDB(t, 1), newFakeCourierRepo(courierJan(true)), december(), newFakePayoutRepo(map[string]string{"so-1": "p-1"}), &eventrecordtest.Outbox{}, clock)

	s, err := uc.Statement(ctxAs(tenant.RoleCustomerUser), "c-1", day("2026-12-01"), day("2026-12-31"))

	require.NoError(t, err)
	require.Len(t, s.Lines, 2)
	assert.Equal(t, "p-1", s.Lines[0].PayoutID)
	assert.Equal(t, int64(700), s.Lines[1].AmountMinor)
	assert.Equal(t, deliveriesDomain.Totals{SubtotalMinor: 700, VATMinor: 147, TotalMinor: 847}, s.Unpaid)
}

func TestStatement_UnknownCourier(t *testing.T) {
	uc := deliveries.NewPayoutsUseCase(newMockGormDB(t, 1), newFakeCourierRepo(), december(), newFakePayoutRepo(nil), &eventrecordtest.Outbox{}, clock)

	_, err := uc.Statement(ctxAs(tenant.RoleCustomerUser), "c-1", day("2026-12-01"), day("2026-12-31"))

	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierNotFound))
}

func TestPay_MarksTheChosenDeliveriesPaid(t *testing.T) {
	payouts := newFakePayoutRepo(nil)
	outbox := &eventrecordtest.Outbox{}
	uc := deliveries.NewPayoutsUseCase(newMockGormDB(t, 1), newFakeCourierRepo(courierJan(true)), december(), payouts, outbox, clock)

	p, err := uc.Pay(ctxAs(tenant.RoleCustomerOwner), deliveries.PayInput{
		CourierID: "c-1", From: day("2026-12-01"), To: day("2026-12-31"), SalesOrderIDs: []string{"so-1", "so-2"}, InvoiceReference: "INV-12",
	})

	require.NoError(t, err)
	require.Same(t, p, payouts.created)
	assert.Equal(t, fixedNow, p.PaidAt)
	assert.Equal(t, deliveriesDomain.Totals{SubtotalMinor: 1200, VATMinor: 252, TotalMinor: 1452}, p.Totals)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "deliveries.payout.paid", e.Subject)
	assert.EqualValues(t, 1452, e.Data()["total_minor"])
}

func TestPay_Refuses(t *testing.T) {
	cases := map[string]struct {
		ctxRole tenant.Role
		orders  []string
		paid    map[string]string
		want    error
	}{
		"not an admin":       {tenant.RoleCustomerUser, []string{"so-1"}, nil, deliveriesDomain.ErrCourierForbidden},
		"already paid":       {tenant.RoleCustomerAdmin, []string{"so-1"}, map[string]string{"so-1": "p-1"}, deliveriesDomain.ErrPayoutAlreadyPaid},
		"outside the period": {tenant.RoleCustomerAdmin, []string{"so-3"}, nil, deliveriesDomain.ErrPayoutOrderNotInPeriod},
		"another courier's":  {tenant.RoleCustomerAdmin, []string{"so-4"}, nil, deliveriesDomain.ErrPayoutOrderNotInPeriod},
		"nothing chosen":     {tenant.RoleCustomerAdmin, nil, nil, deliveriesDomain.ErrPayoutEmpty},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			payouts := newFakePayoutRepo(tc.paid)
			outbox := &eventrecordtest.Outbox{}
			uc := deliveries.NewPayoutsUseCase(newMockGormDB(t, 1), newFakeCourierRepo(courierJan(true)), december(), payouts, outbox, clock)

			_, err := uc.Pay(ctxAs(tc.ctxRole), deliveries.PayInput{CourierID: "c-1", From: day("2026-12-01"), To: day("2026-12-31"), SalesOrderIDs: tc.orders})

			assert.True(t, errors.Is(err, tc.want), "got %v", err)
			assert.Nil(t, payouts.created)
			assert.Empty(t, outbox.Events)
		})
	}
}

func TestVoid_FreesThePayout(t *testing.T) {
	payouts := newFakePayoutRepo(nil)
	payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1", Status: deliveriesDomain.PayoutPaid}
	outbox := &eventrecordtest.Outbox{}
	uc := deliveries.NewPayoutsUseCase(newMockGormDB(t, 2), newFakeCourierRepo(), december(), payouts, outbox, clock)

	p, err := uc.Void(ctxAs(tenant.RoleCustomerOwner), "p-1")

	require.NoError(t, err)
	assert.Equal(t, deliveriesDomain.PayoutVoided, p.Status)
	assert.Same(t, p, payouts.voided)
	assert.Equal(t, []string{"deliveries.payout.voided"}, outbox.Subjects())

	_, err = uc.Void(ctxAs(tenant.RoleCustomerOwner), "p-1")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutAlreadyVoided))
	_, err = uc.Void(ctxAs(tenant.RoleCustomerUser), "p-1")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierForbidden))
}
