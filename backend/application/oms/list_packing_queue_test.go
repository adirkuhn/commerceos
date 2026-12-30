package oms_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListPackingQueue_listsAwaitingOrdersWithTheirLocks(t *testing.T) {
	now := time.Now()
	since := now.Add(-5 * time.Minute)
	picker, packer := "picker", "packer"
	salesOrderRepo := &stubSalesOrderRepo{listResult: []omsDomain.SalesOrder{{ID: "so-1"}, {ID: "so-2"}, {ID: "so-3"}}, listTotal: 3}
	pickingRepo := &stubPickingSessionRepo{openBySalesOrders: []omsDomain.PickingSession{
		{SalesOrderID: "so-1", LockedBy: &picker, LockedAt: &now, LockedSince: &since},
	}}
	packingRepo := &stubPackingSessionRepo{activeBySalesOrders: []omsDomain.PackingSession{
		{SalesOrderID: "so-2", LockedBy: &packer, LockedAt: &now, LockedSince: &since},
	}}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, pickingRepo, packingRepo, &stubPackScanRepo{})

	result, err := uc.Execute(context.Background(), 2, 3, omsDomain.QueueViewAll, omsDomain.QueueDay{})

	require.NoError(t, err)
	assert.True(t, salesOrderRepo.gotListFilter.AwaitingPacking)
	assert.Equal(t, 3, salesOrderRepo.gotListFilter.Limit)
	assert.Equal(t, 3, salesOrderRepo.gotListFilter.Offset)
	assert.Equal(t, []string{"so-1", "so-2", "so-3"}, pickingRepo.gotOpenIDs)
	assert.Equal(t, []string{"so-1", "so-2", "so-3"}, packingRepo.gotActiveIDs)
	assert.Equal(t, int64(3), result.Total)
	require.Len(t, result.Entries, 3)
	require.NotNil(t, result.Entries[0].Lock)
	assert.Equal(t, omsDomain.QueueLockPicking, result.Entries[0].Lock.Activity)
	require.NotNil(t, result.Entries[1].Lock)
	assert.Equal(t, "packer", result.Entries[1].Lock.UserID)
	assert.Nil(t, result.Entries[2].Lock)
}

func TestListPackingQueue_defaultsAndCapsPaging(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{})

	_, err := uc.Execute(context.Background(), 0, 100000, omsDomain.QueueViewAll, omsDomain.QueueDay{})

	require.NoError(t, err)
	assert.Equal(t, 200, salesOrderRepo.gotListFilter.Limit)
	assert.Equal(t, 0, salesOrderRepo.gotListFilter.Offset)
}

func TestListPackingQueue_skipsSessionLookupsForEmptyPage(t *testing.T) {
	pickingRepo := &stubPickingSessionRepo{}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{}, pickingRepo, &stubPackingSessionRepo{}, &stubPackScanRepo{})

	result, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{})

	require.NoError(t, err)
	assert.Empty(t, result.Entries)
	assert.Nil(t, pickingRepo.gotOpenIDs)
}

func TestListPackingQueue_propagatesErrors(t *testing.T) {
	boom := errors.New("boom")
	orders := []omsDomain.SalesOrder{{ID: "so-1"}}

	_, err := appoms.NewListPackingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{listErr: boom}, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{})
	assert.ErrorIs(t, err, boom)

	_, err = appoms.NewListPackingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{listResult: orders}, &stubPickingSessionRepo{openErr: boom}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{})
	assert.ErrorIs(t, err, boom)

	_, err = appoms.NewListPackingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{listResult: orders}, &stubPickingSessionRepo{}, &stubPackingSessionRepo{listActiveErr: boom}, &stubPackScanRepo{}).
		Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{})
	assert.ErrorIs(t, err, boom)
}

func TestListPickingQueue_listsAwaitingPickingOrdersMarkingThoseInPacking(t *testing.T) {
	now := time.Now()
	packer := "packer"
	salesOrderRepo := &stubSalesOrderRepo{listResult: []omsDomain.SalesOrder{{ID: "so-1"}, {ID: "so-2"}, {ID: "so-3"}}, listTotal: 3}
	packingRepo := &stubPackingSessionRepo{activeBySalesOrders: []omsDomain.PackingSession{
		{ID: "pack-1", SalesOrderID: "so-1", LockedBy: &packer, LockedAt: &now, LockedSince: &now},
		{ID: "pack-2", SalesOrderID: "so-2"},
		{ID: "pack-3", SalesOrderID: "so-3"},
	}}
	scans := &stubPackScanRepo{sessionsWithScans: []string{"pack-2"}}
	uc := appoms.NewListPickingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, packingRepo, scans)

	result, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{}, "")

	require.NoError(t, err)
	assert.True(t, salesOrderRepo.gotListFilter.AwaitingPicking)
	assert.False(t, salesOrderRepo.gotListFilter.AwaitingPacking)
	require.Len(t, result.Entries, 3)
	assert.True(t, result.Entries[0].InPacking, "someone is packing it")
	require.NotNil(t, result.Entries[0].Lock)
	assert.Equal(t, omsDomain.QueueLockPacking, result.Entries[0].Lock.Activity)
	assert.True(t, result.Entries[1].InPacking, "packing already recorded something")
	assert.False(t, result.Entries[2].InPacking, "merely opened in packing")
	assert.Equal(t, int64(3), result.Total)
}

func TestListPickingQueue_propagatesScanLookupError(t *testing.T) {
	boom := errors.New("boom")
	uc := appoms.NewListPickingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{listResult: []omsDomain.SalesOrder{{ID: "so-1"}}},
		&stubPickingSessionRepo{}, &stubPackingSessionRepo{activeBySalesOrders: []omsDomain.PackingSession{{ID: "p", SalesOrderID: "so-1"}}}, &stubPackScanRepo{withScansErr: boom})

	_, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{}, "")

	assert.ErrorIs(t, err, boom)
}

type stubOwnDelivery struct {
	methods omsDomain.OwnDeliveryMethods
	err     error
}

func (s stubOwnDelivery) OwnDeliveryMethods(context.Context) (omsDomain.OwnDeliveryMethods, error) {
	return s.methods, s.err
}

var ownFrozen = stubOwnDelivery{methods: omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}}

func TestListPackingQueue_frozenViewListsAppointmentOrdersByAppointment(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		WithOwnDelivery(ownFrozen)

	_, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewFrozen, omsDomain.QueueDay{})

	require.NoError(t, err)
	assert.True(t, salesOrderRepo.gotListFilter.AwaitingPacking)
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: []string{"cb_frozen_delivery"}, Has: true}, salesOrderRepo.gotListFilter.Frozen)
	assert.Equal(t, omsDomain.SalesOrderSortDelivery, salesOrderRepo.gotListFilter.SortBy)
}

func TestListPickingQueue_regularViewLeavesFrozenOrdersOut(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPickingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		WithOwnDelivery(ownFrozen)

	_, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewRegular, omsDomain.QueueDay{}, "")

	require.NoError(t, err)
	assert.True(t, salesOrderRepo.gotListFilter.AwaitingPicking)
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: []string{"cb_frozen_delivery"}, Has: false}, salesOrderRepo.gotListFilter.Frozen)
}

func TestListPackingQueue_allViewDoesNotReadOwnDeliveryMethods(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		WithOwnDelivery(stubOwnDelivery{err: errors.New("must not be read")})

	_, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{})

	require.NoError(t, err)
	assert.Nil(t, salesOrderRepo.gotListFilter.Frozen)
}

func TestListPackingQueue_withoutOwnDeliveryAnAppointmentStillCounts(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{})

	_, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewFrozen, omsDomain.QueueDay{})

	require.NoError(t, err)
	assert.Equal(t, &omsDomain.FrozenFilter{Has: true}, salesOrderRepo.gotListFilter.Frozen)
}

func TestListPackingQueue_ownDeliveryReadErrorFails(t *testing.T) {
	boom := errors.New("boom")
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{}, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		WithOwnDelivery(stubOwnDelivery{err: boom})

	_, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewFrozen, omsDomain.QueueDay{})

	assert.ErrorIs(t, err, boom)
}

func frozenCount(f omsDomain.ListSalesOrdersFilter) int64 {
	if f.Frozen != nil && f.Frozen.Has {
		return 7
	}
	return 130
}

func TestListPackingQueue_splitViewsCountBothTabsOnTheServer(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{countFor: frozenCount}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		WithOwnDelivery(ownFrozen)

	result, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewRegular, omsDomain.QueueDay{})

	require.NoError(t, err)
	require.NotNil(t, result.Counts)
	assert.Equal(t, appoms.QueueCounts{Regular: 130, Frozen: 7}, *result.Counts)
	for _, f := range salesOrderRepo.gotCountFilters {
		assert.True(t, f.AwaitingPacking, "the tab counts are the packing queue's")
		assert.Nil(t, f.DeliveryFrom)
	}
	assert.Nil(t, salesOrderRepo.gotDayFilter, "day chips only on the frozen view")
	assert.Nil(t, result.Days)
}

func TestListQueue_allViewHasNoTabCounts(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPickingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{})

	result, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewAll, omsDomain.QueueDay{}, "")

	require.NoError(t, err)
	assert.Nil(t, result.Counts)
	assert.Empty(t, salesOrderRepo.gotCountFilters)
}

func TestListPickingQueue_frozenViewNarrowsToTheNextDeliveryDayWithItsDayCounts(t *testing.T) {
	sat := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	sun := sat.AddDate(0, 0, 1)
	days := []omsDomain.DeliveryDayCount{{Date: &sat, Count: 120}, {Date: &sun, Count: 40}, {Count: 3}}
	salesOrderRepo := &stubSalesOrderRepo{dayCounts: days, countFor: frozenCount}
	uc := appoms.NewListPickingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		WithOwnDelivery(ownFrozen)

	result, err := uc.Execute(context.Background(), 2, 100, omsDomain.QueueViewFrozen, omsDomain.QueueDay{Next: true}, "")

	require.NoError(t, err)
	require.NotNil(t, salesOrderRepo.gotDayFilter)
	assert.True(t, salesOrderRepo.gotDayFilter.AwaitingPicking)
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: []string{"cb_frozen_delivery"}, Has: true}, salesOrderRepo.gotDayFilter.Frozen)
	assert.Nil(t, salesOrderRepo.gotDayFilter.DeliveryFrom, "the day chips count every day")
	assert.Equal(t, days, result.Days)
	require.NotNil(t, result.Day)
	assert.Equal(t, "2026-12-12", result.Day.String())
	require.NotNil(t, salesOrderRepo.gotListFilter.DeliveryFrom)
	assert.Equal(t, sat, *salesOrderRepo.gotListFilter.DeliveryFrom)
	assert.Equal(t, sat, *salesOrderRepo.gotListFilter.DeliveryTo)
	assert.Equal(t, 100, salesOrderRepo.gotListFilter.Offset)
	require.NotNil(t, result.Counts)
	assert.Equal(t, int64(7), result.Counts.Frozen)
}

func TestListPackingQueue_frozenViewNotScheduledDay(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{})

	result, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewFrozen, omsDomain.QueueDay{Unscheduled: true})

	require.NoError(t, err)
	assert.True(t, salesOrderRepo.gotListFilter.DeliveryUnscheduled)
	assert.Equal(t, "none", result.Day.String())
}

func TestListPackingQueue_dayIsIgnoredOutsideTheFrozenView(t *testing.T) {
	sat := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewListPackingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{})

	result, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewRegular, omsDomain.QueueDay{Date: &sat})

	require.NoError(t, err)
	assert.Nil(t, salesOrderRepo.gotListFilter.DeliveryFrom)
	assert.Nil(t, result.Day)
}

func TestListPackingQueue_countErrorsFail(t *testing.T) {
	boom := errors.New("boom")
	_, err := appoms.NewListPackingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{countErr: boom}, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		Execute(context.Background(), 1, 20, omsDomain.QueueViewRegular, omsDomain.QueueDay{})
	assert.ErrorIs(t, err, boom)

	_, err = appoms.NewListPackingQueueUseCase(newMockGormDB(t), &stubSalesOrderRepo{dayCountErr: boom}, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		Execute(context.Background(), 1, 20, omsDomain.QueueViewFrozen, omsDomain.QueueDay{})
	assert.ErrorIs(t, err, boom)
}

func TestListPickingQueue_searchNarrowsThePageButNotTheTabCounts(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{countFor: frozenCount}
	uc := appoms.NewListPickingQueueUseCase(newMockGormDB(t), salesOrderRepo, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
		WithOwnDelivery(ownFrozen)

	result, err := uc.Execute(context.Background(), 1, 20, omsDomain.QueueViewRegular, omsDomain.QueueDay{}, "  1042 ")

	require.NoError(t, err)
	assert.Equal(t, "1042", salesOrderRepo.gotListFilter.Search)
	assert.True(t, salesOrderRepo.gotListFilter.AwaitingPicking)
	require.NotNil(t, result.Counts)
	assert.Equal(t, appoms.QueueCounts{Regular: 130, Frozen: 7}, *result.Counts, "the tabs count the whole queue")
	for _, f := range salesOrderRepo.gotCountFilters {
		assert.Empty(t, f.Search)
	}
}

// #393: both queues, regular and all views, list the order that waited
// longest first; the scanner's screens use the same use cases.
func TestQueues_listTheOldestOrderFirst(t *testing.T) {
	for _, view := range []omsDomain.QueueView{omsDomain.QueueViewRegular, omsDomain.QueueViewAll} {
		packing := &stubSalesOrderRepo{}
		_, err := appoms.NewListPackingQueueUseCase(newMockGormDB(t), packing, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
			WithOwnDelivery(ownFrozen).Execute(context.Background(), 1, 20, view, omsDomain.QueueDay{})
		require.NoError(t, err)
		assert.Equal(t, omsDomain.SalesOrderSortOccurredAt, packing.gotListFilter.SortBy, "packing %s", view)
		assert.Equal(t, omsDomain.SortAsc, packing.gotListFilter.SortDir, "packing %s", view)

		picking := &stubSalesOrderRepo{}
		_, err = appoms.NewListPickingQueueUseCase(newMockGormDB(t), picking, &stubPickingSessionRepo{}, &stubPackingSessionRepo{}, &stubPackScanRepo{}).
			WithOwnDelivery(ownFrozen).Execute(context.Background(), 1, 20, view, omsDomain.QueueDay{}, "Ana")
		require.NoError(t, err)
		assert.Equal(t, omsDomain.SalesOrderSortOccurredAt, picking.gotListFilter.SortBy, "picking %s, with a search", view)
		assert.Equal(t, omsDomain.SortAsc, picking.gotListFilter.SortDir, "picking %s", view)
	}
}
