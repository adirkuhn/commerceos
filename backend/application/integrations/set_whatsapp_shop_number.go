package integrations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SetWhatsAppShopNumberUseCase sets the shop's own WhatsApp number on its
// WhatsApp connection: the number customers write to, and confirm their
// own number with (#344). An empty phone clears it.
type SetWhatsAppShopNumberUseCase struct {
	db       *gorm.DB
	connRepo integrationsDomain.ConnectionRepository
	outbox   eventrecord.Enqueuer
}

func NewSetWhatsAppShopNumberUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository, outbox eventrecord.Enqueuer) *SetWhatsAppShopNumberUseCase {
	return &SetWhatsAppShopNumberUseCase{db: db, connRepo: connRepo, outbox: outbox}
}

func (uc *SetWhatsAppShopNumberUseCase) Execute(ctx context.Context, connectionID, phone string) (*integrationsDomain.Connection, error) {
	var number *string
	if phone != "" {
		n, err := customersDomain.NormalizePhoneE164(phone)
		if err != nil {
			return nil, fmt.Errorf("setWhatsAppShopNumber: %w", err)
		}
		number = &n
	}
	var result *integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.connRepo.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		if existing.Provider != integrationsDomain.ProviderWhatsApp {
			return integrationsDomain.ErrNotWhatsAppConnection
		}
		before := *existing
		existing.WhatsAppShopPhoneE164 = number
		existing.UpdatedAt = time.Now()
		if err := uc.connRepo.Update(ctx, existing); err != nil {
			return err
		}
		result = existing
		return recordConnectionUpdated(ctx, uc.outbox, *existing, eventrecord.NewChanges().
			Set("whatsapp_shop_phone", before.WhatsAppShopPhoneE164, existing.WhatsAppShopPhoneE164))
	})
	if err != nil {
		if errors.Is(err, integrationsDomain.ErrNotWhatsAppConnection) || errors.Is(err, integrationsDomain.ErrConnectionNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("setWhatsAppShopNumber: %w", err)
	}
	return result, nil
}
