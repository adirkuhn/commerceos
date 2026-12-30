package oms_test

import (
	"testing"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseQueueView(t *testing.T) {
	for raw, want := range map[string]omsDomain.QueueView{
		"": omsDomain.QueueViewAll, "all": omsDomain.QueueViewAll,
		"regular": omsDomain.QueueViewRegular, "frozen": omsDomain.QueueViewFrozen,
	} {
		got, err := omsDomain.ParseQueueView(raw)
		require.NoError(t, err, raw)
		assert.Equal(t, want, got, raw)
	}

	_, err := omsDomain.ParseQueueView("chilled")
	assert.ErrorIs(t, err, omsDomain.ErrQueueViewUnknown)
}

func TestQueueView_narrowsTheFilter(t *testing.T) {
	own := []string{"cb_frozen_delivery"}

	all := omsDomain.ListSalesOrdersFilter{AwaitingPacking: true}
	omsDomain.QueueViewAll.Narrow(&all, own)
	assert.Nil(t, all.Frozen)
	assert.Equal(t, omsDomain.SalesOrderSortOccurredAt, all.SortBy, "#393: the order that waited longest first")
	assert.Equal(t, omsDomain.SortAsc, all.SortDir)

	regular := omsDomain.ListSalesOrdersFilter{}
	omsDomain.QueueViewRegular.Narrow(&regular, own)
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: own, Has: false}, regular.Frozen)
	assert.Equal(t, omsDomain.SalesOrderSortOccurredAt, regular.SortBy, "#393: oldest first")
	assert.Equal(t, omsDomain.SortAsc, regular.SortDir)

	frozen := omsDomain.ListSalesOrdersFilter{}
	omsDomain.QueueViewFrozen.Narrow(&frozen, own)
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: own, Has: true}, frozen.Frozen)
	assert.Equal(t, omsDomain.SalesOrderSortDelivery, frozen.SortBy, "frozen runs by delivery appointment")
	assert.Equal(t, omsDomain.SortAsc, frozen.SortDir)
}

func TestParseQueueDay(t *testing.T) {
	for _, raw := range []string{"", "all"} {
		d, err := omsDomain.ParseQueueDay(raw)
		require.NoError(t, err)
		assert.Equal(t, omsDomain.QueueDay{}, d, raw)
	}
	d, err := omsDomain.ParseQueueDay("none")
	require.NoError(t, err)
	assert.True(t, d.Unscheduled)
	d, err = omsDomain.ParseQueueDay("next")
	require.NoError(t, err)
	assert.True(t, d.Next)
	d, err = omsDomain.ParseQueueDay("2026-12-12")
	require.NoError(t, err)
	require.NotNil(t, d.Date)
	assert.Equal(t, "2026-12-12", d.String())

	_, err = omsDomain.ParseQueueDay("tomorrow")
	assert.ErrorIs(t, err, omsDomain.ErrQueueDayInvalid)
}

func TestQueueDay_resolveNextIsTheEarliestBookedDay(t *testing.T) {
	sat := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	sun := sat.AddDate(0, 0, 1)
	next := omsDomain.QueueDay{Next: true}

	got := next.Resolve([]omsDomain.DeliveryDayCount{{Date: &sat, Count: 2}, {Date: &sun, Count: 1}, {Count: 4}})
	assert.Equal(t, "2026-12-12", got.String())

	assert.Equal(t, omsDomain.QueueDay{}, next.Resolve([]omsDomain.DeliveryDayCount{{Count: 3}}), "nothing booked: every day")
	assert.Equal(t, omsDomain.QueueDay{}, next.Resolve(nil))

	day := omsDomain.QueueDay{Date: &sun}
	assert.Equal(t, day, day.Resolve([]omsDomain.DeliveryDayCount{{Date: &sat}}), "a chosen day stays")
}

func TestQueueDay_narrowsTheFilter(t *testing.T) {
	sat := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

	var f omsDomain.ListSalesOrdersFilter
	omsDomain.QueueDay{Date: &sat}.Narrow(&f)
	require.NotNil(t, f.DeliveryFrom)
	require.NotNil(t, f.DeliveryTo)
	assert.Equal(t, sat, *f.DeliveryFrom)
	assert.Equal(t, sat, *f.DeliveryTo)
	assert.False(t, f.DeliveryUnscheduled)

	f = omsDomain.ListSalesOrdersFilter{}
	omsDomain.QueueDay{Unscheduled: true}.Narrow(&f)
	assert.True(t, f.DeliveryUnscheduled)
	assert.Nil(t, f.DeliveryFrom)

	f = omsDomain.ListSalesOrdersFilter{}
	omsDomain.QueueDay{}.Narrow(&f)
	assert.Equal(t, omsDomain.ListSalesOrdersFilter{}, f)
}
