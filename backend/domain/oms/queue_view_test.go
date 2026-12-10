package oms_test

import (
	"testing"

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
	assert.Empty(t, all.SortBy)

	regular := omsDomain.ListSalesOrdersFilter{}
	omsDomain.QueueViewRegular.Narrow(&regular, own)
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: own, Has: false}, regular.Frozen)
	assert.Empty(t, regular.SortBy, "regular keeps the queue's own order")

	frozen := omsDomain.ListSalesOrdersFilter{}
	omsDomain.QueueViewFrozen.Narrow(&frozen, own)
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: own, Has: true}, frozen.Frozen)
	assert.Equal(t, omsDomain.SalesOrderSortDelivery, frozen.SortBy, "frozen runs by delivery appointment")
	assert.Equal(t, omsDomain.SortAsc, frozen.SortDir)
}
