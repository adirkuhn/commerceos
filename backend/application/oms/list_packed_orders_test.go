package oms_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

type stubPackedLister struct {
	out              []omsDomain.PackedOrder
	err              error
	got              omsDomain.PackedOrdersFilter
	gotFrom, gotTo   time.Time
	gotLimit, gotOff int
}

func (s *stubPackedLister) ListPacked(_ context.Context, f omsDomain.PackedOrdersFilter, limit, offset int) ([]omsDomain.PackedOrder, int64, error) {
	s.got, s.gotFrom, s.gotTo, s.gotLimit, s.gotOff = f, f.From, f.To, limit, offset
	return s.out, int64(len(s.out)), s.err
}

func day(d string) appoms.ListPackedOrdersInput {
	return appoms.ListPackedOrdersInput{From: d, Page: 1, PerPage: 20}
}

type stubPackedLabels struct {
	out    map[string]appoms.PackedLabel
	err    error
	gotIDs []string
}

func (s *stubPackedLabels) LabelsFor(_ context.Context, ids []string) (map[string]appoms.PackedLabel, error) {
	s.gotIDs = ids
	return s.out, s.err
}

var amsterdam = &stubListSettings{settings: settingsDomain.TenantSettings{Timezone: "Europe/Amsterdam"}}

func TestListPackedOrders_listsTheDayInTheShopsTimezoneWithLabels(t *testing.T) {
	packedAt := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	lister := &stubPackedLister{out: []omsDomain.PackedOrder{
		{Order: omsDomain.SalesOrder{ID: "so-1"}, PackedAt: packedAt, PackedBy: "ana"},
		{Order: omsDomain.SalesOrder{ID: "so-2"}, PackedAt: packedAt, PackedBy: "bo"},
	}}
	labels := &stubPackedLabels{out: map[string]appoms.PackedLabel{"so-1": {ShipmentID: "sh-1", Carrier: 1, Barcode: "3S123"}}}
	uc := appoms.NewListPackedOrdersUseCase(newMockGormDB(t), lister, amsterdam, labels)

	got, err := uc.Execute(context.Background(), appoms.ListPackedOrdersInput{From: "2026-12-09", Page: 2, PerPage: 10})

	require.NoError(t, err)
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	assert.True(t, time.Date(2026, 12, 9, 0, 0, 0, 0, ams).Equal(lister.gotFrom), "from local midnight")
	assert.True(t, time.Date(2026, 12, 10, 0, 0, 0, 0, ams).Equal(lister.gotTo))
	assert.Equal(t, 10, lister.gotLimit)
	assert.Equal(t, 10, lister.gotOff)
	assert.Equal(t, "2026-12-09", got.From)
	assert.Equal(t, "2026-12-09", got.To)
	assert.Equal(t, int64(2), got.Total)
	assert.Equal(t, []string{"so-1", "so-2"}, labels.gotIDs)
	require.NotNil(t, got.Orders[0].Label)
	assert.Equal(t, "3S123", got.Orders[0].Label.Barcode)
	assert.Nil(t, got.Orders[1].Label, "no label yet")
	assert.Equal(t, "ana", got.Orders[0].PackedBy)
}

func TestListPackedOrders_defaultsToTodayInTheShopsTimezone(t *testing.T) {
	lister := &stubPackedLister{}
	uc := appoms.NewListPackedOrdersUseCase(newMockGormDB(t), lister, amsterdam, &stubPackedLabels{})
	uc.Now = func() time.Time { return time.Date(2026, 12, 9, 23, 30, 0, 0, time.UTC) } // 00:30 on the 10th in Amsterdam

	got, err := uc.Execute(context.Background(), appoms.ListPackedOrdersInput{})

	require.NoError(t, err)
	assert.Equal(t, "2026-12-10", got.From)
	assert.Equal(t, 20, lister.gotLimit)
}

func TestListPackedOrders_skipsLabelsForAnEmptyDay(t *testing.T) {
	labels := &stubPackedLabels{err: errors.New("must not be read")}
	got, err := appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{}, amsterdam, labels).Execute(context.Background(), day("2026-12-09"))

	require.NoError(t, err)
	assert.Empty(t, got.Orders)
}

func TestListPackedOrders_errors(t *testing.T) {
	boom := errors.New("boom")
	one := []omsDomain.PackedOrder{{Order: omsDomain.SalesOrder{ID: "so-1"}}}

	_, err := appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{}, amsterdam, nil).Execute(context.Background(), day("12/09/2026"))
	assert.ErrorIs(t, err, omsDomain.ErrPackedDayInvalid)

	_, err = appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{}, &stubListSettings{err: boom}, nil).Execute(context.Background(), day(""))
	assert.ErrorIs(t, err, boom)

	_, err = appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{err: boom}, amsterdam, nil).Execute(context.Background(), day(""))
	assert.ErrorIs(t, err, boom)

	_, err = appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{out: one}, amsterdam, &stubPackedLabels{err: boom}).Execute(context.Background(), day(""))
	assert.ErrorIs(t, err, boom)
}

func TestListPackedOrders_listsADayRangeFrozenOnlyWithASearch(t *testing.T) {
	lister := &stubPackedLister{}
	uc := appoms.NewListPackedOrdersUseCase(newMockGormDB(t), lister, amsterdam, nil).WithOwnDelivery(ownFrozen)

	got, err := uc.Execute(context.Background(), appoms.ListPackedOrdersInput{From: "2026-12-08", To: "2026-12-10", View: omsDomain.QueueViewFrozen, Search: "ana"})

	require.NoError(t, err)
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	assert.True(t, time.Date(2026, 12, 8, 0, 0, 0, 0, ams).Equal(lister.gotFrom))
	assert.True(t, time.Date(2026, 12, 11, 0, 0, 0, 0, ams).Equal(lister.gotTo), "the last day is included")
	assert.Equal(t, &omsDomain.FrozenFilter{OwnDeliveryMethods: []string{"cb_frozen_delivery"}, Has: true}, lister.got.Frozen)
	assert.Equal(t, "ana", lister.got.Search)
	assert.Equal(t, "2026-12-08", got.From)
	assert.Equal(t, "2026-12-10", got.To)
}

func TestListPackedOrders_allDoesNotReadOwnDeliveryMethods(t *testing.T) {
	lister := &stubPackedLister{}
	uc := appoms.NewListPackedOrdersUseCase(newMockGormDB(t), lister, amsterdam, nil).WithOwnDelivery(stubOwnDelivery{err: errors.New("must not be read")})

	_, err := uc.Execute(context.Background(), appoms.ListPackedOrdersInput{View: omsDomain.QueueViewAll})

	require.NoError(t, err)
	assert.Nil(t, lister.got.Frozen)
}

func TestListPackedOrders_refusesARangeEndingBeforeItStarts(t *testing.T) {
	_, err := appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{}, amsterdam, nil).
		Execute(context.Background(), appoms.ListPackedOrdersInput{From: "2026-12-10", To: "2026-12-09"})
	assert.ErrorIs(t, err, omsDomain.ErrPackedDayInvalid)

	_, err = appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{}, amsterdam, nil).
		Execute(context.Background(), appoms.ListPackedOrdersInput{From: "2026-12-10", To: "soon"})
	assert.ErrorIs(t, err, omsDomain.ErrPackedDayInvalid)

	boom := errors.New("boom")
	_, err = appoms.NewListPackedOrdersUseCase(newMockGormDB(t), &stubPackedLister{}, amsterdam, nil).WithOwnDelivery(stubOwnDelivery{err: boom}).
		Execute(context.Background(), appoms.ListPackedOrdersInput{View: omsDomain.QueueViewRegular})
	assert.ErrorIs(t, err, boom)
}
