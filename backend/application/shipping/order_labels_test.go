package shipping_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type fakeShipmentsByOrders struct {
	out    []shippingDomain.Shipment
	err    error
	gotIDs []string
}

func (f *fakeShipmentsByOrders) FindBySalesOrderIDs(_ context.Context, ids []string) ([]shippingDomain.Shipment, error) {
	f.gotIDs = ids
	return f.out, f.err
}

func TestOrderLabels_givesEachOrderItsNewestActiveLabel(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	cancelled := t0.Add(3 * time.Hour)
	repo := &fakeShipmentsByOrders{out: []shippingDomain.Shipment{
		{ID: "a-old", SalesOrderID: "a", CreatedAt: t0},
		{ID: "a-new", SalesOrderID: "a", CreatedAt: t0.Add(time.Hour)},
		{ID: "a-cancelled", SalesOrderID: "a", CreatedAt: t0.Add(2 * time.Hour), CancelledAt: &cancelled},
		{ID: "b-cancelled", SalesOrderID: "b", CreatedAt: t0, CancelledAt: &cancelled},
	}}

	got, err := appshipping.NewOrderLabelsUseCase(newMockGormDB(t, 1), repo).Execute(context.Background(), []string{"a", "b"})

	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, repo.gotIDs)
	assert.Equal(t, "a-new", got["a"].ID)
	_, hasB := got["b"]
	assert.False(t, hasB, "a cancelled label is no label")
}

func TestOrderLabels_asksNothingForNoOrders(t *testing.T) {
	repo := &fakeShipmentsByOrders{}
	got, err := appshipping.NewOrderLabelsUseCase(newMockGormDB(t, 0), repo).Execute(context.Background(), nil)

	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Nil(t, repo.gotIDs)
}

func TestOrderLabels_failsWhenTheLabelsCannotBeRead(t *testing.T) {
	boom := errors.New("boom")
	_, err := appshipping.NewOrderLabelsUseCase(newMockGormDB(t, 1), &fakeShipmentsByOrders{err: boom}).Execute(context.Background(), []string{"a"})
	assert.ErrorIs(t, err, boom)
}
