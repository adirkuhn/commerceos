package shipping_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type fakeCustomCarriers struct {
	list    []shippingDomain.CustomCarrier
	created *shippingDomain.CustomCarrier
	updated *shippingDomain.CustomCarrier
	deleted string
}

func (f *fakeCustomCarriers) List(context.Context) ([]shippingDomain.CustomCarrier, error) {
	return f.list, nil
}

func (f *fakeCustomCarriers) Get(_ context.Context, id string) (*shippingDomain.CustomCarrier, error) {
	for i := range f.list {
		if f.list[i].ID == id {
			c := f.list[i]
			return &c, nil
		}
	}
	return nil, shippingDomain.ErrCarrierNotFound
}

func (f *fakeCustomCarriers) Create(_ context.Context, c *shippingDomain.CustomCarrier) error {
	c.ID = "c-new"
	f.created = c
	return nil
}

func (f *fakeCustomCarriers) Update(_ context.Context, c *shippingDomain.CustomCarrier) error {
	f.updated = c
	return nil
}

func (f *fakeCustomCarriers) Delete(_ context.Context, id string) error {
	f.deleted = id
	return nil
}

type fakeMappings struct {
	list    []shippingDomain.MethodMapping
	created *shippingDomain.MethodMapping
	updated *shippingDomain.MethodMapping
	deleted string
}

func (f *fakeMappings) List(context.Context) ([]shippingDomain.MethodMapping, error) { return f.list, nil }

func (f *fakeMappings) Get(_ context.Context, id string) (*shippingDomain.MethodMapping, error) {
	for i := range f.list {
		if f.list[i].ID == id {
			m := f.list[i]
			return &m, nil
		}
	}
	return nil, shippingDomain.ErrMappingNotFound
}

func (f *fakeMappings) FindByMethod(_ context.Context, method string) (*shippingDomain.MethodMapping, error) {
	for i := range f.list {
		if f.list[i].ShippingMethod == method {
			m := f.list[i]
			return &m, nil
		}
	}
	return nil, nil
}

func (f *fakeMappings) Create(_ context.Context, m *shippingDomain.MethodMapping) error {
	m.ID = "m-new"
	f.created = m
	return nil
}

func (f *fakeMappings) Update(_ context.Context, m *shippingDomain.MethodMapping) error {
	f.updated = m
	return nil
}

func (f *fakeMappings) Delete(_ context.Context, id string) error {
	f.deleted = id
	return nil
}

func (f *fakeMappings) CountByCarrier(_ context.Context, key shippingDomain.CarrierKey) (int64, error) {
	var n int64
	for _, m := range f.list {
		if m.Carrier == key {
			n++
		}
	}
	return n, nil
}

var fixedNow = func() time.Time { return time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC) }

func userCtx() context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), "tenant-1"), tenant.RoleCustomerUser)
}

func TestCarriers_ListsBuiltInThenOwn(t *testing.T) {
	repo := &fakeCustomCarriers{list: []shippingDomain.CustomCarrier{{ID: "c-1", Name: "Snel Koeriers"}}}
	uc := appshipping.NewCarriersUseCase(newMockGormDB(t, 1), repo, &fakeMappings{}, &eventrecordtest.Outbox{}, fixedNow)

	got, err := uc.List(userCtx())

	require.NoError(t, err)
	require.Len(t, got, len(shippingDomain.BuiltInCarriers())+1)
	assert.Equal(t, shippingDomain.CarrierKeyPostNL, got[0].Key)
	assert.Equal(t, shippingDomain.CarrierInfo{Key: "c-1", Name: "Snel Koeriers"}, got[len(got)-1])
}

func TestCarriers_CreateTrimsAndRecords(t *testing.T) {
	repo := &fakeCustomCarriers{}
	outbox := &eventrecordtest.Outbox{}
	uc := appshipping.NewCarriersUseCase(newMockGormDB(t, 1), repo, &fakeMappings{}, outbox, fixedNow)

	c, err := uc.Create(adminCtx(), "  Fietskoerier ")

	require.NoError(t, err)
	assert.Equal(t, "Fietskoerier", c.Name)
	assert.Equal(t, "tenant-1", repo.created.TenantID)
	assert.Equal(t, fixedNow(), repo.created.CreatedAt)
	assert.Equal(t, []string{"shipping.carrier.created"}, outbox.Subjects())
}

func TestCarriers_CreateRefusesTakenName(t *testing.T) {
	repo := &fakeCustomCarriers{list: []shippingDomain.CustomCarrier{{ID: "c-1", Name: "Snel"}}}
	uc := appshipping.NewCarriersUseCase(newMockGormDB(t, 2), repo, &fakeMappings{}, &eventrecordtest.Outbox{}, fixedNow)

	_, err := uc.Create(adminCtx(), "snel")
	assert.ErrorIs(t, err, shippingDomain.ErrCarrierNameTaken)
	_, err = uc.Create(adminCtx(), "DPD")
	assert.ErrorIs(t, err, shippingDomain.ErrCarrierNameTaken)
	assert.Nil(t, repo.created)
}

func TestCarriers_RenameKeepsOwnNameAndRecordsChange(t *testing.T) {
	repo := &fakeCustomCarriers{list: []shippingDomain.CustomCarrier{{ID: "c-1", Name: "Snel"}, {ID: "c-2", Name: "Traag"}}}
	outbox := &eventrecordtest.Outbox{}
	uc := appshipping.NewCarriersUseCase(newMockGormDB(t, 2), repo, &fakeMappings{}, outbox, fixedNow)

	c, err := uc.Rename(adminCtx(), "c-1", "SNEL")
	require.NoError(t, err)
	assert.Equal(t, "SNEL", c.Name, "changing only the case of its own name is fine")
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, [2]any{"Snel", "SNEL"}, ev.Changes()["name"])

	_, err = uc.Rename(adminCtx(), "c-1", "traag")
	assert.ErrorIs(t, err, shippingDomain.ErrCarrierNameTaken)
}

func TestCarriers_DeleteRefusesCarrierInUse(t *testing.T) {
	repo := &fakeCustomCarriers{list: []shippingDomain.CustomCarrier{{ID: "c-1", Name: "Snel"}}}
	mappings := &fakeMappings{list: []shippingDomain.MethodMapping{{ID: "m-1", Carrier: "c-1"}}}
	uc := appshipping.NewCarriersUseCase(newMockGormDB(t, 1), repo, mappings, &eventrecordtest.Outbox{}, fixedNow)

	assert.ErrorIs(t, uc.Delete(adminCtx(), "c-1"), shippingDomain.ErrCarrierInUse)
	assert.Empty(t, repo.deleted)
}

func TestCarriers_DeleteRecords(t *testing.T) {
	repo := &fakeCustomCarriers{list: []shippingDomain.CustomCarrier{{ID: "c-1", Name: "Snel"}}}
	outbox := &eventrecordtest.Outbox{}
	uc := appshipping.NewCarriersUseCase(newMockGormDB(t, 1), repo, &fakeMappings{}, outbox, fixedNow)

	require.NoError(t, uc.Delete(adminCtx(), "c-1"))
	assert.Equal(t, "c-1", repo.deleted)
	assert.Equal(t, []string{"shipping.carrier.deleted"}, outbox.Subjects())
}

func TestCarriers_OnlyAdminsChangeThem(t *testing.T) {
	repo := &fakeCustomCarriers{list: []shippingDomain.CustomCarrier{{ID: "c-1", Name: "Snel"}}}
	uc := appshipping.NewCarriersUseCase(newMockGormDB(t, 0), repo, &fakeMappings{}, &eventrecordtest.Outbox{}, fixedNow)

	_, err := uc.Create(userCtx(), "X")
	assert.ErrorIs(t, err, shippingDomain.ErrShippingConfigForbidden)
	_, err = uc.Rename(userCtx(), "c-1", "X")
	assert.ErrorIs(t, err, shippingDomain.ErrShippingConfigForbidden)
	assert.ErrorIs(t, uc.Delete(userCtx(), "c-1"), shippingDomain.ErrShippingConfigForbidden)
}
