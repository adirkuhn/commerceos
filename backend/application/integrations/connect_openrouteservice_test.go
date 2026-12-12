package integrations_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type fakeProbe struct {
	gotKey string
	err    error
}

func (f *fakeProbe) Probe(_ context.Context, key string) error {
	f.gotKey = key
	return f.err
}

type recordedEvent struct {
	subject string
	payload map[string]any
}

func recordingOutbox(into *[]recordedEvent) *mocks.OutboxRepo {
	return &mocks.OutboxRepo{EnqueueFn: func(_ context.Context, subject, _ string, payload []byte, _ time.Time) error {
		var p map[string]any
		_ = json.Unmarshal(payload, &p)
		*into = append(*into, recordedEvent{subject: subject, payload: p})
		return nil
	}}
}

func TestConnectOpenRouteService_checksTheKeyThenSavesItEncrypted(t *testing.T) {
	var created *integrationsDomain.Connection
	connRepo := &mocks.ConnectionRepo{CreateFn: func(_ context.Context, c *integrationsDomain.Connection) error {
		c.ID = "conn-ors-1"
		created = c
		return nil
	}}
	var evs []recordedEvent
	probe := &fakeProbe{}
	uc := appintegrations.NewConnectOpenRouteServiceUseCase(newMockGormDB(t), connRepo, probe, recordingOutbox(&evs), testEncryptionSecret)

	conn, err := uc.Execute(tenant.WithTenantID(context.Background(), "tenant-1"), "  ors-key  ")

	require.NoError(t, err)
	assert.Equal(t, "ors-key", probe.gotKey)
	require.NotNil(t, created)
	assert.Equal(t, integrationsDomain.ProviderOpenRouteService, created.Provider)
	assert.Equal(t, integrationsDomain.StatusConnected, created.Status)
	assert.Empty(t, created.StoreURL)
	assert.NotContains(t, created.ConsumerSecretEncrypted, "ors-key")
	plain, err := crypto.Decrypt(testEncryptionSecret, created.ConsumerSecretEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "ors-key", plain)
	require.Len(t, evs, 1)
	assert.Equal(t, "integrations.connection.connected", evs[0].subject)
	assert.Equal(t, "openrouteservice", evs[0].payload["provider"])
	assert.Equal(t, "conn-ors-1", conn.ID)
}

func TestConnectOpenRouteService_replacesTheKeyOfAnEarlierConnection(t *testing.T) {
	var updated *integrationsDomain.Connection
	connRepo := &mocks.ConnectionRepo{
		FindByStoreFn: func(_ context.Context, p integrationsDomain.Provider, _ integrationsDomain.StoreURL) (*integrationsDomain.Connection, error) {
			require.Equal(t, integrationsDomain.ProviderOpenRouteService, p)
			return &integrationsDomain.Connection{ID: "conn-old", Provider: p, Status: integrationsDomain.StatusDisconnected}, nil
		},
		UpdateFn: func(_ context.Context, c *integrationsDomain.Connection) error { updated = c; return nil },
	}
	var evs []recordedEvent
	uc := appintegrations.NewConnectOpenRouteServiceUseCase(newMockGormDB(t), connRepo, &fakeProbe{}, recordingOutbox(&evs), testEncryptionSecret)

	_, err := uc.Execute(tenant.WithTenantID(context.Background(), "tenant-1"), "new-key")

	require.NoError(t, err)
	require.NotNil(t, updated)
	assert.Equal(t, "conn-old", updated.ID)
	assert.Equal(t, integrationsDomain.StatusConnected, updated.Status)
}

func TestConnectOpenRouteService_refusedOrMissingKeyIsNotSaved(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), "tenant-1")
	uc := appintegrations.NewConnectOpenRouteServiceUseCase(newMockGormDBNoTx(t), &mocks.ConnectionRepo{},
		&fakeProbe{err: integrationsDomain.ErrOpenRouteServiceKeyInvalid}, &mocks.OutboxRepo{}, testEncryptionSecret)

	_, err := uc.Execute(ctx, "bad")
	assert.ErrorIs(t, err, integrationsDomain.ErrOpenRouteServiceKeyInvalid)

	_, err = uc.Execute(ctx, "  ")
	assert.ErrorIs(t, err, integrationsDomain.ErrOpenRouteServiceKeyRequired)

	_, err = uc.Execute(context.Background(), "k")
	assert.ErrorIs(t, err, integrationsDomain.ErrNoTenantContext)

	down := appintegrations.NewConnectOpenRouteServiceUseCase(newMockGormDBNoTx(t), &mocks.ConnectionRepo{},
		&fakeProbe{err: errors.New("timeout")}, &mocks.OutboxRepo{}, testEncryptionSecret)
	_, err = down.Execute(ctx, "k")
	assert.ErrorIs(t, err, integrationsDomain.ErrConnectionTestFailed)
}

func orsConnection(t *testing.T, key string) *integrationsDomain.Connection {
	enc, err := crypto.Encrypt(testEncryptionSecret, key)
	require.NoError(t, err)
	return &integrationsDomain.Connection{ID: "conn-ors-1", Provider: integrationsDomain.ProviderOpenRouteService, ConsumerSecretEncrypted: enc, Status: integrationsDomain.StatusError}
}

func TestTestOpenRouteService_aWorkingKeyMarksItConnected(t *testing.T) {
	var updated *integrationsDomain.Connection
	connRepo := &mocks.ConnectionRepo{
		FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return orsConnection(t, "ors-key"), nil },
		UpdateFn:   func(_ context.Context, c *integrationsDomain.Connection) error { updated = c; return nil },
	}
	var evs []recordedEvent
	probe := &fakeProbe{}
	uc := appintegrations.NewTestOpenRouteServiceUseCase(newMockGormDB(t), connRepo, probe, recordingOutbox(&evs), testEncryptionSecret)

	conn, err := uc.Execute(tenant.WithTenantID(context.Background(), "tenant-1"), "conn-ors-1")

	require.NoError(t, err)
	assert.Equal(t, "ors-key", probe.gotKey)
	assert.Equal(t, integrationsDomain.StatusConnected, conn.Status)
	assert.Equal(t, integrationsDomain.StatusConnected, updated.Status)
	require.Len(t, evs, 1)
	assert.Equal(t, "integrations.connection.tested", evs[0].subject)
}

func TestTestOpenRouteService_aRefusedKeyMarksItInError(t *testing.T) {
	var updated *integrationsDomain.Connection
	connRepo := &mocks.ConnectionRepo{
		FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return orsConnection(t, "bad"), nil },
		UpdateFn:   func(_ context.Context, c *integrationsDomain.Connection) error { updated = c; return nil },
	}
	var evs []recordedEvent
	uc := appintegrations.NewTestOpenRouteServiceUseCase(newMockGormDB(t), connRepo,
		&fakeProbe{err: integrationsDomain.ErrOpenRouteServiceKeyInvalid}, recordingOutbox(&evs), testEncryptionSecret)

	conn, err := uc.Execute(tenant.WithTenantID(context.Background(), "tenant-1"), "conn-ors-1")

	assert.ErrorIs(t, err, integrationsDomain.ErrOpenRouteServiceKeyInvalid)
	assert.ErrorIs(t, err, integrationsDomain.ErrConnectionTestFailed)
	assert.Equal(t, integrationsDomain.StatusError, conn.Status)
	assert.Equal(t, integrationsDomain.StatusError, updated.Status)
	assert.Len(t, evs, 1, "the status change is recorded")
}

func TestTestOpenRouteService_onlyTestsAnOpenRouteServiceConnection(t *testing.T) {
	connRepo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) {
		return &integrationsDomain.Connection{ID: "c", Provider: integrationsDomain.ProviderMyParcel}, nil
	}}
	uc := appintegrations.NewTestOpenRouteServiceUseCase(newMockGormDB(t), connRepo, &fakeProbe{}, &mocks.OutboxRepo{}, testEncryptionSecret)

	_, err := uc.Execute(tenant.WithTenantID(context.Background(), "tenant-1"), "c")

	assert.ErrorIs(t, err, integrationsDomain.ErrNotOpenRouteService)
}

func TestTestOpenRouteService_aRefusedKeyShowsItsOwnCode(t *testing.T) {
	refused := fmt.Errorf("%w: %w", integrationsDomain.ErrOpenRouteServiceKeyInvalid, deliveriesDomain.ErrRoutingKeyInvalid)
	connRepo := &mocks.ConnectionRepo{
		FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return orsConnection(t, "bad"), nil },
		UpdateFn:   func(context.Context, *integrationsDomain.Connection) error { return nil },
	}
	var evs []recordedEvent
	uc := appintegrations.NewTestOpenRouteServiceUseCase(newMockGormDB(t), connRepo, &fakeProbe{err: refused}, recordingOutbox(&evs), testEncryptionSecret)

	_, err := uc.Execute(tenant.WithTenantID(context.Background(), "tenant-1"), "conn-ors-1")

	code, _, ok := errs.CodeOf(err)
	require.True(t, ok)
	assert.Equal(t, "OPENROUTESERVICE_KEY_INVALID", code)
}
