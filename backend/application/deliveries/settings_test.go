package deliveries_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestGetSettings_NothingSavedIsEmpty(t *testing.T) {
	uc := deliveries.NewGetSettingsUseCase(newMockGormDB(t, 1), &fakeSettingsRepo{})

	got, err := uc.Execute(ctxAs(tenant.RoleCustomerUser))

	require.NoError(t, err)
	assert.Empty(t, got.OwnDeliveryMethods)
	assert.Empty(t, got.ColdChainCategoryIDs)
}

func TestGetSettings_ReturnsWhatIsSaved(t *testing.T) {
	saved := deliveriesDomain.NewSettings("tenant-1", []string{"cb_frozen_delivery"}, []string{"cat-1"})
	uc := deliveries.NewGetSettingsUseCase(newMockGormDB(t, 1), &fakeSettingsRepo{saved: &saved})

	got, err := uc.Execute(ctxAs(tenant.RoleCustomerUser))

	require.NoError(t, err)
	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}, got.OwnDeliveryMethods)
}

func TestUpdateSettings_SavesNormalizedAndRecordsTheChange(t *testing.T) {
	before := deliveriesDomain.NewSettings("tenant-1", []string{"old_van"}, nil)
	repo := &fakeSettingsRepo{saved: &before}
	outbox := &eventrecordtest.Outbox{}
	uc := deliveries.NewUpdateSettingsUseCase(newMockGormDB(t, 1), repo, outbox)

	got, err := uc.Execute(ctxAs(tenant.RoleCustomerAdmin), deliveries.UpdateSettingsInput{
		OwnDeliveryMethods: []string{" cb_frozen_delivery "}, ColdChainCategoryIDs: []string{"cat-1"},
	})

	require.NoError(t, err)
	require.NotNil(t, repo.upserted)
	assert.Equal(t, "tenant-1", repo.upserted.TenantID)
	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}, repo.upserted.OwnDeliveryMethods)
	assert.False(t, repo.upserted.UpdatedAt.IsZero())
	assert.Equal(t, repo.upserted, got)
	assert.Equal(t, []string{"deliveries.settings.updated"}, outbox.Subjects())
	changes := outbox.Events[0].Payload["changes"].(map[string]any)
	assert.Contains(t, changes, "own_delivery_methods")
	assert.Contains(t, changes, "cold_chain_category_ids")
}

func TestUpdateSettings_OnlyOwnersAndAdmins(t *testing.T) {
	repo := &fakeSettingsRepo{}
	uc := deliveries.NewUpdateSettingsUseCase(newMockGormDB(t, 0), repo, &eventrecordtest.Outbox{})

	_, err := uc.Execute(ctxAs(tenant.RoleCustomerUser), deliveries.UpdateSettingsInput{})

	assert.ErrorIs(t, err, deliveriesDomain.ErrSettingsForbidden)
	assert.Nil(t, repo.upserted)
}

func TestGetSettings_OwnDeliveryMethods(t *testing.T) {
	saved := deliveriesDomain.NewSettings("tenant-1", []string{"cb_frozen_delivery"}, nil)
	uc := deliveries.NewGetSettingsUseCase(newMockGormDB(t, 1), &fakeSettingsRepo{saved: &saved})

	got, err := uc.OwnDeliveryMethods(ctxAs(tenant.RoleCustomerUser))

	require.NoError(t, err)
	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}, got)
}
