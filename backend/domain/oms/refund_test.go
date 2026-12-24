package oms_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestRefundPayment_Validate(t *testing.T) {
	today := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		p    omsDomain.RefundPayment
		want error
	}{
		{"today", omsDomain.RefundPayment{PaidOn: today}, nil},
		{"earlier day", omsDomain.RefundPayment{PaidOn: today.AddDate(0, 0, -3), Reference: "re_1"}, nil},
		{"later on today counts as today", omsDomain.RefundPayment{PaidOn: time.Date(2026, 12, 24, 23, 0, 0, 0, time.UTC)}, nil},
		{"no date", omsDomain.RefundPayment{}, omsDomain.ErrRefundPaidOnRequired},
		{"tomorrow", omsDomain.RefundPayment{PaidOn: today.AddDate(0, 0, 1)}, omsDomain.ErrRefundPaidOnInFuture},
		{"long reference", omsDomain.RefundPayment{PaidOn: today, Reference: strings.Repeat("x", 201)}, omsDomain.ErrRefundReferenceTooLong},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.ErrorIs(t, c.p.Validate(today), c.want)
			if c.want == nil {
				assert.NoError(t, c.p.Validate(today))
			}
		})
	}
}

func TestSalesOrderRefund_MarkPaid(t *testing.T) {
	r := omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen, AmountMinorUnits: 545}
	paidOn := time.Date(2026, 12, 20, 13, 30, 0, 0, time.UTC)

	require.True(t, r.MarkPaid(omsDomain.RefundPayment{PaidOn: paidOn, Reference: "  re_1 "}))
	assert.Equal(t, omsDomain.RefundStatePaid, r.State)
	assert.Equal(t, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), *r.PaidOn)
	assert.Equal(t, "re_1", r.Reference)
	assert.False(t, r.IsOpen())

	assert.False(t, r.MarkPaid(omsDomain.RefundPayment{PaidOn: paidOn.AddDate(0, 0, 1), Reference: "other"}), "paid already: nothing changes")
	assert.Equal(t, "re_1", r.Reference)
	assert.Equal(t, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), *r.PaidOn)
}

func TestSalesOrderRefunds_OpenMinorUnits(t *testing.T) {
	rs := omsDomain.SalesOrderRefunds{
		{State: omsDomain.RefundStateOpen, AmountMinorUnits: 545},
		{State: omsDomain.RefundStatePaid, AmountMinorUnits: 1000},
		{State: omsDomain.RefundStateOpen, AmountMinorUnits: 5},
	}
	assert.Equal(t, int64(550), rs.OpenMinorUnits())
	assert.True(t, rs.HasOpen())
	assert.False(t, omsDomain.SalesOrderRefunds{{State: omsDomain.RefundStatePaid}}.HasOpen())
	assert.Zero(t, omsDomain.SalesOrderRefunds(nil).OpenMinorUnits())
}
