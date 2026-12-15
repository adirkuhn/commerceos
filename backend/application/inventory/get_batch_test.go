package inventory_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinv "github.com/adirkuhn/commerceos/application/inventory"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
)

type stubBatchFinder struct {
	batch *invDomain.Batch
	err   error
}

func (s *stubBatchFinder) FindByID(_ context.Context, _ string) (*invDomain.Batch, error) {
	return s.batch, s.err
}

type stubBatchMovementLister struct {
	movements []invDomain.StockMovement
	err       error
	gotID     string
}

func (s *stubBatchMovementLister) ListByBatch(_ context.Context, batchID string) ([]invDomain.StockMovement, error) {
	s.gotID = batchID
	return s.movements, s.err
}

func batchFixtures() (*stubBatchFinder, *stubBatchMovementLister) {
	return &stubBatchFinder{batch: &invDomain.Batch{ID: "b-1", SKUID: "sku-1", WarehouseID: "w-1", LotNumber: "L-42"}},
		&stubBatchMovementLister{movements: []invDomain.StockMovement{{QuantityDelta: 10}, {QuantityDelta: -3}}}
}

func TestGetBatch_returnsTheBatchWithWhatIsLeft(t *testing.T) {
	batches, movements := batchFixtures()
	uc := appinv.NewGetBatchUseCase(newMockGormDB(t), batches, movements)

	got, err := uc.Execute(context.Background(), "b-1")

	require.NoError(t, err)
	assert.Equal(t, "b-1", movements.gotID)
	assert.Equal(t, invDomain.Batch{ID: "b-1", SKUID: "sku-1", WarehouseID: "w-1", LotNumber: "L-42", Quantity: 7}, *got)
}

func TestGetBatch_unknownBatchIsNotFound(t *testing.T) {
	batches, movements := batchFixtures()
	batches.batch, batches.err = nil, invDomain.ErrBatchNotFound
	uc := appinv.NewGetBatchUseCase(newMockGormDB(t), batches, movements)

	_, err := uc.Execute(context.Background(), "missing")

	assert.ErrorIs(t, err, invDomain.ErrBatchNotFound)
}

func TestGetBatch_passesRepositoryErrorsOn(t *testing.T) {
	boom := errors.New("db down")
	t.Run("batch", func(t *testing.T) {
		batches, movements := batchFixtures()
		batches.batch, batches.err = nil, boom
		_, err := appinv.NewGetBatchUseCase(newMockGormDB(t), batches, movements).Execute(context.Background(), "b-1")
		assert.ErrorIs(t, err, boom)
	})
	t.Run("movements", func(t *testing.T) {
		batches, movements := batchFixtures()
		movements.err = boom
		_, err := appinv.NewGetBatchUseCase(newMockGormDB(t), batches, movements).Execute(context.Background(), "b-1")
		assert.ErrorIs(t, err, boom)
	})
}
