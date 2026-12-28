package messagecenter_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type memTracking struct {
	s     mcDomain.TrackingSettings
	saves int
	err   error
}

func (m *memTracking) Get(context.Context) (mcDomain.TrackingSettings, error) { return m.s, m.err }
func (m *memTracking) Save(_ context.Context, s mcDomain.TrackingSettings) error {
	m.s, m.saves = s, m.saves+1
	return nil
}

// #343: switching WooCommerce's parcel messages on is recorded; saving
// the same choice changes nothing.
func TestTrackingSettings(t *testing.T) {
	repo, outbox := &memTracking{}, &eventrecordtest.Outbox{}
	ctx := tenant.AsTenant(context.Background(), "tenant-1")
	uc := appmc.NewTrackingSettingsUseCase(newMockGormDB(t, 3), repo, outbox)

	got, err := uc.Update(ctx, mcDomain.TrackingSettings{WooCommerce: true})
	require.NoError(t, err)
	assert.True(t, got.WooCommerce)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, events.TrackingSettingsUpdated.Subject, outbox.Events[0].Subject)

	_, err = uc.Update(ctx, mcDomain.TrackingSettings{WooCommerce: true})
	require.NoError(t, err)
	assert.Equal(t, 1, repo.saves)
	assert.Len(t, outbox.Events, 1)

	got, err = uc.Get(ctx)
	require.NoError(t, err)
	assert.True(t, got.WooCommerce)
}

// #342: switching the refund messages on is a change of its own.
func TestTrackingSettings_refunds(t *testing.T) {
	repo, outbox := &memTracking{}, &eventrecordtest.Outbox{}
	ctx := tenant.AsTenant(context.Background(), "tenant-1")
	uc := appmc.NewTrackingSettingsUseCase(newMockGormDB(t, 2), repo, outbox)

	got, err := uc.Update(ctx, mcDomain.TrackingSettings{WooCommerceRefunds: true})
	require.NoError(t, err)
	assert.True(t, got.WooCommerceRefunds)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, [2]any{false, true}, outbox.Events[0].Changes()["woocommerce_refunds"])
	assert.Equal(t, 1, repo.saves)
}

func TestTrackingSettings_readFailure(t *testing.T) {
	uc := appmc.NewTrackingSettingsUseCase(newMockGormDB(t, 1), &memTracking{err: errors.New("db down")}, &eventrecordtest.Outbox{})
	_, err := uc.Get(tenant.AsTenant(context.Background(), "tenant-1"))
	assert.ErrorContains(t, err, "db down")
}
