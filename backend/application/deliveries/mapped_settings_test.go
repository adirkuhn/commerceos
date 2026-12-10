package deliveries_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type storedSettings struct{ s deliveriesDomain.Settings }

func (f storedSettings) Execute(context.Context) (*deliveriesDomain.Settings, error) {
	s := f.s
	return &s, nil
}

type mappedMethods struct {
	methods omsDomain.OwnDeliveryMethods
	err     error
}

func (f mappedMethods) OwnDeliveryMethods(context.Context) (omsDomain.OwnDeliveryMethods, error) {
	return f.methods, f.err
}

func TestMappedSettings_TakesMethodsFromMappings(t *testing.T) {
	stored := storedSettings{s: deliveriesDomain.NewSettings("t-1", []string{"old_method"}, []string{"cat-1"})}
	uc := appdeliveries.NewMappedSettingsUseCase(stored, mappedMethods{methods: omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}})

	got, err := uc.Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}, got.OwnDeliveryMethods, "the stored list is no longer read")
	assert.Equal(t, []string{"cat-1"}, got.ColdChainCategoryIDs)
	methods, err := uc.OwnDeliveryMethods(context.Background())
	require.NoError(t, err)
	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}, methods)
}

func TestMappedSettings_FailsWhenMappingsFail(t *testing.T) {
	uc := appdeliveries.NewMappedSettingsUseCase(storedSettings{}, mappedMethods{err: errors.New("db down")})

	_, err := uc.Execute(context.Background())

	assert.Error(t, err)
}
