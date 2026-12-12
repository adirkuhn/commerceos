package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ConnectOpenRouteServiceUseCase connects the shop's route planner for its
// own deliveries: one credential (the API key), checked with a real call
// before it is saved, so a typo never shows as "connected". Connecting
// again replaces the key on the same connection.
type ConnectOpenRouteServiceUseCase struct {
	db               *gorm.DB
	connRepo         integrationsDomain.ConnectionRepository
	probe            integrationsDomain.RoutePlannerProbe
	outboxRepo       outbox.Repository
	encryptionSecret string
}

func NewConnectOpenRouteServiceUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository, probe integrationsDomain.RoutePlannerProbe,
	outboxRepo outbox.Repository, encryptionSecret string) *ConnectOpenRouteServiceUseCase {
	return &ConnectOpenRouteServiceUseCase{db: db, connRepo: connRepo, probe: probe, outboxRepo: outboxRepo, encryptionSecret: encryptionSecret}
}

func (uc *ConnectOpenRouteServiceUseCase) Execute(ctx context.Context, apiKey string) (*integrationsDomain.Connection, error) {
	tenantID := tenant.IDFromContext(ctx)
	if tenantID == "" {
		return nil, fmt.Errorf("connectOpenRouteService: %w", integrationsDomain.ErrNoTenantContext)
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, fmt.Errorf("connectOpenRouteService: %w", integrationsDomain.ErrOpenRouteServiceKeyRequired)
	}
	if err := uc.probe.Probe(ctx, apiKey); err != nil {
		return nil, fmt.Errorf("connectOpenRouteService: %w", routePlannerFailure(err))
	}
	encrypted, err := crypto.Encrypt(uc.encryptionSecret, apiKey)
	if err != nil {
		return nil, fmt.Errorf("connectOpenRouteService: %w", err)
	}

	var conn integrationsDomain.Connection
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		now := time.Now()
		conn = integrationsDomain.Connection{
			TenantID: tenantID, Provider: integrationsDomain.ProviderOpenRouteService,
			ConsumerSecretEncrypted: encrypted, Status: integrationsDomain.StatusConnected,
			CreatedAt: now, UpdatedAt: now,
		}
		if _, err := integrationsDomain.SaveConnection(ctx, uc.connRepo, &conn); err != nil {
			return err
		}
		event := events.IntegrationConnected{
			Base:     events.Base{EventID: idgen.NewV4(), OccurredAt: now},
			TenantID: tenantID, Provider: string(integrationsDomain.ProviderOpenRouteService), ConnectionID: conn.ID,
		}
		payload, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("marshal event: %w", err)
		}
		return uc.outboxRepo.Enqueue(ctx, event.EventName(), event.EventID, payload, event.OccurredAt)
	})
	if err != nil {
		return nil, fmt.Errorf("connectOpenRouteService: %w", err)
	}
	return &conn, nil
}

// TestOpenRouteServiceUseCase checks a saved route planner key with a real
// call and stores the outcome as the connection's status (connected or
// error), recording integrations.connection.tested either way.
type TestOpenRouteServiceUseCase struct {
	db               *gorm.DB
	connRepo         integrationsDomain.ConnectionRepository
	probe            integrationsDomain.RoutePlannerProbe
	outbox           eventrecord.Enqueuer
	encryptionSecret string
}

func NewTestOpenRouteServiceUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository, probe integrationsDomain.RoutePlannerProbe,
	outbox eventrecord.Enqueuer, encryptionSecret string) *TestOpenRouteServiceUseCase {
	return &TestOpenRouteServiceUseCase{db: db, connRepo: connRepo, probe: probe, outbox: outbox, encryptionSecret: encryptionSecret}
}

// Execute returns the connection with its new status; a failed check is
// also returned as an error (ErrConnectionTestFailed, keeping
// ErrOpenRouteServiceKeyInvalid's code when the key was refused). The
// failure must not leave the transaction, or the status change would roll
// back with it.
func (uc *TestOpenRouteServiceUseCase) Execute(ctx context.Context, id string) (*integrationsDomain.Connection, error) {
	var conn integrationsDomain.Connection
	var testErr error
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.connRepo.FindByID(ctx, id)
		if err != nil {
			return err
		}
		if existing.Provider != integrationsDomain.ProviderOpenRouteService {
			return integrationsDomain.ErrNotOpenRouteService
		}
		conn = *existing
		key, err := crypto.Decrypt(uc.encryptionSecret, conn.ConsumerSecretEncrypted)
		if err != nil {
			testErr = err
		} else {
			testErr = uc.probe.Probe(ctx, key)
		}
		before := conn.Status
		conn.Status = NextStatusAfterTest(testErr)
		conn.UpdatedAt = time.Now()
		if err := uc.connRepo.Update(ctx, &conn); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ConnectionTested, conn.ID,
			eventrecord.Data{"provider": string(conn.Provider), "succeeded": testErr == nil},
			eventrecord.NewChanges().Set("status", string(before), string(conn.Status)))
	})
	if err != nil {
		return nil, fmt.Errorf("testOpenRouteService: %w", err)
	}
	if testErr != nil {
		return &conn, routePlannerFailure(testErr)
	}
	return &conn, nil
}

// routePlannerFailure is a failed key check as ErrConnectionTestFailed; a
// refused key keeps its own code so the reader knows to fix the key.
func routePlannerFailure(cause error) error {
	if errors.Is(cause, integrationsDomain.ErrOpenRouteServiceKeyInvalid) {
		return &classifiedTestFailure{cause: cause}
	}
	return fmt.Errorf("%w: %w", integrationsDomain.ErrConnectionTestFailed, cause)
}
