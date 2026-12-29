package integrations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SetWhatsAppAssistantUseCase switches a WhatsApp connection's assistant
// (the bot that answers customers' messages) on or off (#379); see
// domain/integrations.Connection.WhatsAppAssistantEnabled.
type SetWhatsAppAssistantUseCase struct {
	db       *gorm.DB
	connRepo integrationsDomain.ConnectionRepository
	outbox   eventrecord.Enqueuer
}

func NewSetWhatsAppAssistantUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository, outbox eventrecord.Enqueuer) *SetWhatsAppAssistantUseCase {
	return &SetWhatsAppAssistantUseCase{db: db, connRepo: connRepo, outbox: outbox}
}

func (uc *SetWhatsAppAssistantUseCase) Execute(ctx context.Context, connectionID string, enabled bool) (*integrationsDomain.Connection, error) {
	var result *integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.connRepo.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		if existing.Provider != integrationsDomain.ProviderWhatsApp {
			return integrationsDomain.ErrNotWhatsAppConnection
		}
		before := existing.WhatsAppAssistantEnabled
		existing.WhatsAppAssistantEnabled = enabled
		existing.UpdatedAt = time.Now()
		if err := uc.connRepo.Update(ctx, existing); err != nil {
			return err
		}
		result = existing
		return recordConnectionUpdated(ctx, uc.outbox, *existing, eventrecord.NewChanges().
			Set("whatsapp_assistant_enabled", before, enabled))
	})
	if err != nil {
		if errors.Is(err, integrationsDomain.ErrNotWhatsAppConnection) || errors.Is(err, integrationsDomain.ErrConnectionNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("setWhatsAppAssistant: %w", err)
	}
	return result, nil
}
