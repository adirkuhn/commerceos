package integrations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// RegisterPaymentWebhookUseCase creates a payment connection's webhook
// endpoint at the provider with the connection's own key, and saves the
// signing secret the provider returns (#413), so the merchant no longer
// copies the URL into the provider's dashboard and the secret back.
// Unregister removes it again when the connection goes.
type RegisterPaymentWebhookUseCase struct {
	db               *gorm.DB
	connRepo         integrationsDomain.ConnectionRepository
	registrars       integrationsDomain.PaymentWebhookRegistrars
	encryptionSecret string
	publicAPIBaseURL string
	outbox           eventrecord.Enqueuer
}

func NewRegisterPaymentWebhookUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository,
	registrars integrationsDomain.PaymentWebhookRegistrars, encryptionSecret, publicAPIBaseURL string,
	outbox eventrecord.Enqueuer) *RegisterPaymentWebhookUseCase {
	return &RegisterPaymentWebhookUseCase{db: db, connRepo: connRepo, registrars: registrars,
		encryptionSecret: encryptionSecret, publicAPIBaseURL: publicAPIBaseURL, outbox: outbox}
}

// Execute registers the connection's webhook. The provider is called
// outside the transaction; the secret is saved in one afterwards.
func (uc *RegisterPaymentWebhookUseCase) Execute(ctx context.Context, connectionID string) error {
	conn, reg, err := uc.registrar(ctx, connectionID)
	if err != nil {
		return fmt.Errorf("registerPaymentWebhook: %w", err)
	}
	secret, err := reg.Register(ctx, uc.url(conn))
	if err != nil {
		return fmt.Errorf("registerPaymentWebhook: %w", err)
	}
	encrypted, err := crypto.Encrypt(uc.encryptionSecret, secret)
	if err != nil {
		return fmt.Errorf("registerPaymentWebhook: encrypt: %w", err)
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		current, err := uc.connRepo.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		current.WebhookSecretEncrypted = encrypted
		current.UpdatedAt = time.Now()
		if err := uc.connRepo.Update(ctx, current); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ConnectionWebhookRegistered, current.ID,
			eventrecord.Data{"provider": string(current.Provider)})
	})
	if err != nil {
		return fmt.Errorf("registerPaymentWebhook: %w", err)
	}
	return nil
}

// Unregister removes the provider's endpoint for the connection's URL.
// A connection without a registrable webhook is left alone.
func (uc *RegisterPaymentWebhookUseCase) Unregister(ctx context.Context, connectionID string) error {
	conn, reg, err := uc.registrar(ctx, connectionID)
	if err != nil {
		if errors.Is(err, integrationsDomain.ErrPaymentWebhookUnsupported) {
			return nil
		}
		return fmt.Errorf("unregisterPaymentWebhook: %w", err)
	}
	if err := reg.Unregister(ctx, uc.url(conn)); err != nil {
		return fmt.Errorf("unregisterPaymentWebhook: %w", err)
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		return eventrecord.Record(ctx, uc.outbox, events.ConnectionWebhookUnregistered, conn.ID,
			eventrecord.Data{"provider": string(conn.Provider)})
	})
	if err != nil {
		return fmt.Errorf("unregisterPaymentWebhook: %w", err)
	}
	return nil
}

// registrar reads the connection and builds the provider's registrar from
// its key.
func (uc *RegisterPaymentWebhookUseCase) registrar(ctx context.Context, connectionID string) (*integrationsDomain.Connection, integrationsDomain.PaymentWebhookRegistrar, error) {
	var conn *integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		conn, err = uc.connRepo.FindByID(ctx, connectionID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if !conn.Provider.IsPaymentProvider() {
		return nil, nil, integrationsDomain.ErrPaymentWebhookUnsupported
	}
	key, err := crypto.Decrypt(uc.encryptionSecret, conn.ConsumerSecretEncrypted)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt key: %w", err)
	}
	reg, err := uc.registrars.NewPaymentWebhookRegistrar(conn.Provider, key)
	if err != nil {
		return nil, nil, err
	}
	return conn, reg, nil
}

func (uc *RegisterPaymentWebhookUseCase) url(conn *integrationsDomain.Connection) string {
	return providerWebhookIngestURL(uc.publicAPIBaseURL, conn.TenantID, conn.Provider)
}
