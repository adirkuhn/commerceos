package deliveries

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func testCourier(t *testing.T) *Courier {
	t.Helper()
	c, err := NewCourier("t-1", CourierInput{
		Name: "Jan", Kind: CourierPerson, CurrencyCode: "EUR", VATRateBasisPoints: 2100,
		DefaultRate: Rate{FixedMinor: 500},
		MethodRates: map[string]Rate{"cb_frozen_delivery": {FixedMinor: 300, PerKmMinor: 40}},
	})
	require.NoError(t, err)
	c.ID = "c-1"
	return c
}

func assignment(order, number, method, date string, meters *int) Assignment {
	return Assignment{SalesOrderID: order, OrderNumber: number, CourierID: "c-1", ShippingMethod: method, DeliveryDate: day(date), DistanceMeters: meters}
}

func TestNewStatement_PricesEachDeliveryAndTotalsWhatIsUnpaid(t *testing.T) {
	c := testCourier(t)
	s := NewStatement(c, day("2026-12-01"), day("2026-12-31"), []Assignment{
		assignment("so-2", "1002", "cb_frozen_delivery", "2026-12-12", intp(10_000)),
		assignment("so-1", "1001", "flat_rate", "2026-12-05", nil),
		assignment("so-3", "1003", "flat_rate", "2026-12-12", nil),
	}, map[string]string{"so-3": "p-9"})

	require.Len(t, s.Lines, 3)
	assert.Equal(t, []string{"1001", "1002", "1003"}, []string{s.Lines[0].OrderNumber, s.Lines[1].OrderNumber, s.Lines[2].OrderNumber}, "by day, then number")
	assert.Equal(t, int64(500), s.Lines[0].AmountMinor)
	assert.Equal(t, int64(700), s.Lines[1].AmountMinor)
	assert.Equal(t, "p-9", s.Lines[2].PayoutID)
	assert.Equal(t, Totals{SubtotalMinor: 1200, VATMinor: 252, TotalMinor: 1452}, s.Unpaid, "paid deliveries are left out")
	assert.Equal(t, 0, s.NeedsKm)
}

func TestNewStatement_CountsDeliveriesStillMissingTheirKm(t *testing.T) {
	s := NewStatement(testCourier(t), day("2026-12-01"), day("2026-12-31"), []Assignment{
		assignment("so-1", "1001", "cb_frozen_delivery", "2026-12-05", nil),
	}, nil)

	assert.True(t, s.Lines[0].NeedsKm)
	assert.Equal(t, int64(300), s.Lines[0].AmountMinor, "only the fixed part until the km are known")
	assert.Equal(t, 1, s.NeedsKm)
}

func TestTotalsFor_RoundsVATHalfUp(t *testing.T) {
	assert.Equal(t, Totals{SubtotalMinor: 250, VATMinor: 53, TotalMinor: 303}, TotalsFor([]int64{100, 150}, 2100))
	assert.Equal(t, Totals{SubtotalMinor: 100, VATMinor: 0, TotalMinor: 100}, TotalsFor([]int64{100}, 0))
}

func TestNewPayout(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	c := testCourier(t)
	s := NewStatement(c, day("2026-12-01"), day("2026-12-31"), []Assignment{
		assignment("so-1", "1001", "flat_rate", "2026-12-05", nil),
		assignment("so-2", "1002", "cb_frozen_delivery", "2026-12-12", intp(10_000)),
		assignment("so-3", "1003", "cb_frozen_delivery", "2026-12-13", nil),
		assignment("so-4", "1004", "flat_rate", "2026-12-14", nil),
	}, map[string]string{"so-4": "p-1"})

	t.Run("creates a payment to pay for the chosen deliveries and freezes their amounts", func(t *testing.T) {
		p, err := NewPayout(s, []string{"so-1", "so-2"}, " december ", now)

		require.NoError(t, err)
		assert.Equal(t, PayoutOpen, p.Status)
		assert.Empty(t, p.InvoiceReference)
		assert.Equal(t, "december", p.Note)
		assert.Equal(t, "c-1", p.CourierID)
		assert.Equal(t, "Jan", p.CourierName)
		assert.Equal(t, "EUR", p.CurrencyCode)
		assert.Equal(t, 2100, p.VATRateBasisPoints)
		assert.Equal(t, now, p.CreatedAt)
		assert.Nil(t, p.PaidAt)
		assert.Nil(t, p.PaidOn)
		assert.Equal(t, 2, p.Deliveries)
		assert.Equal(t, []string{"so-1", "so-2"}, p.SalesOrderIDs())
		require.Len(t, p.Lines, 2)
		assert.Equal(t, Rate{FixedMinor: 300, PerKmMinor: 40}, p.Lines[1].Rate)
		assert.Equal(t, Totals{SubtotalMinor: 1200, VATMinor: 252, TotalMinor: 1452}, p.Totals)
	})

	cases := map[string]struct {
		orders []string
		want   error
	}{
		"nothing chosen":        {nil, ErrPayoutEmpty},
		"already paid":          {[]string{"so-4"}, ErrPayoutAlreadyPaid},
		"km still missing":      {[]string{"so-3"}, ErrPayoutNeedsKm},
		"not on this statement": {[]string{"so-99"}, ErrPayoutOrderNotInPeriod},
		"chosen twice is fine":  {[]string{"so-1", "so-1"}, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := NewPayout(s, tc.orders, "", now)
			if tc.want == nil {
				require.NoError(t, err)
				assert.Len(t, p.Lines, 1)
				return
			}
			assert.True(t, errors.Is(err, tc.want), "got %v", err)
		})
	}
}

func TestPayout_Void(t *testing.T) {
	now := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	for _, from := range []PayoutStatus{PayoutOpen, PayoutPaid} {
		p := &Payout{Status: from}

		require.NoError(t, p.Void(now), from)
		assert.Equal(t, PayoutVoided, p.Status)
		assert.Equal(t, &now, p.VoidedAt)
		assert.True(t, errors.Is(p.Void(now), ErrPayoutAlreadyVoided))
	}
}

func TestAssignment_SetDistance(t *testing.T) {
	a := Assignment{}
	require.NoError(t, a.SetDistance(intp(1200)))
	assert.Equal(t, 1200, *a.DistanceMeters)
	require.NoError(t, a.SetDistance(nil))
	assert.Nil(t, a.DistanceMeters)
	assert.True(t, errors.Is(a.SetDistance(intp(-1)), ErrAssignmentInvalidDistance))
}
