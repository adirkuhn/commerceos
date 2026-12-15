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

type stubWarehouseFinder struct {
	warehouse *invDomain.Warehouse
	err       error
	gotID     string
}

func (s *stubWarehouseFinder) FindByID(_ context.Context, id string) (*invDomain.Warehouse, error) {
	s.gotID = id
	return s.warehouse, s.err
}

func TestGetWarehouse_returnsTheWarehouse(t *testing.T) {
	finder := &stubWarehouseFinder{warehouse: &invDomain.Warehouse{ID: "w-1", Name: "Main store", City: "Utrecht", Active: true}}
	uc := appinv.NewGetWarehouseUseCase(newMockGormDB(t), finder)

	got, err := uc.Execute(context.Background(), "w-1")

	require.NoError(t, err)
	assert.Equal(t, "w-1", finder.gotID)
	assert.Equal(t, invDomain.Warehouse{ID: "w-1", Name: "Main store", City: "Utrecht", Active: true}, *got)
}

func TestGetWarehouse_unknownWarehouseIsNotFound(t *testing.T) {
	uc := appinv.NewGetWarehouseUseCase(newMockGormDB(t), &stubWarehouseFinder{err: invDomain.ErrWarehouseNotFound})

	_, err := uc.Execute(context.Background(), "missing")

	assert.ErrorIs(t, err, invDomain.ErrWarehouseNotFound)
}

func TestGetWarehouse_passesRepositoryErrorsOn(t *testing.T) {
	boom := errors.New("db down")
	uc := appinv.NewGetWarehouseUseCase(newMockGormDB(t), &stubWarehouseFinder{err: boom})

	_, err := uc.Execute(context.Background(), "w-1")

	assert.ErrorIs(t, err, boom)
}
