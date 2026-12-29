package integrations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WhatsAppLinkView is Integrations ▸ WhatsApp's live state (#368).
type WhatsAppLinkView struct {
	Link            integrationsDomain.WhatsAppLink
	SavedNumber     *string // the shop's number as saved
	CanFill         bool    // nothing saved, and the gateway told the linked number
	NumberDiffers   bool    // a number is saved and the linked one is another
	AdminKeySet     bool    // a gateway admin key is stored
	AdminKeyRefused bool    // the gateway refused the stored admin key
}

// GetWhatsAppLinkUseCase reads the connection's real state from its
// gateway. It only reads: filling the shop's number is
// SetWhatsAppShopNumberUseCase, which the page calls when CanFill (a
// typed number is never overwritten without asking). The gateway is asked
// outside the tenant transaction and gives up after a few seconds; a
// gateway that does not answer is the state "unreachable", not an error.
type GetWhatsAppLinkUseCase struct {
	db               *gorm.DB
	connRepo         integrationsDomain.ConnectionRepository
	readers          integrationsDomain.EvolutionInstanceReaderFactory
	encryptionSecret string
}

func NewGetWhatsAppLinkUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository, readers integrationsDomain.EvolutionInstanceReaderFactory, encryptionSecret string) *GetWhatsAppLinkUseCase {
	return &GetWhatsAppLinkUseCase{db: db, connRepo: connRepo, readers: readers, encryptionSecret: encryptionSecret}
}

func (uc *GetWhatsAppLinkUseCase) Execute(ctx context.Context, connectionID string) (*WhatsAppLinkView, error) {
	var conn *integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		c, err := uc.connRepo.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		if c.Provider != integrationsDomain.ProviderWhatsApp {
			return integrationsDomain.ErrNotWhatsAppConnection
		}
		conn = c
		return nil
	})
	if err != nil {
		if errors.Is(err, integrationsDomain.ErrNotWhatsAppConnection) || errors.Is(err, integrationsDomain.ErrConnectionNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("getWhatsAppLink: %w", err)
	}

	apiKey, err := crypto.Decrypt(uc.encryptionSecret, conn.ConsumerSecretEncrypted)
	if err != nil {
		return nil, fmt.Errorf("getWhatsAppLink: decrypt instance key: %w", err)
	}
	adminKey := ""
	if conn.WhatsAppGatewayAdminKeyEncrypted != "" {
		if adminKey, err = crypto.Decrypt(uc.encryptionSecret, conn.WhatsAppGatewayAdminKeyEncrypted); err != nil {
			return nil, fmt.Errorf("getWhatsAppLink: decrypt admin key: %w", err)
		}
	}
	reader, err := uc.readers.NewInstanceReader(conn.StoreURL.String(), conn.ConsumerKey, apiKey, adminKey)
	if err != nil {
		return nil, fmt.Errorf("getWhatsAppLink: %w", err)
	}

	status, statusErr := reader.Status(ctx)
	view := &WhatsAppLinkView{SavedNumber: conn.WhatsAppShopPhoneE164, AdminKeySet: adminKey != ""}
	var instance *integrationsDomain.EvolutionInstance
	if statusErr == nil && adminKey != "" {
		in, err := reader.Instance(ctx)
		switch {
		case errors.Is(err, integrationsDomain.ErrEvolutionUnauthorized):
			view.AdminKeyRefused = true
		case err == nil:
			instance = in
		}
		// any other failure: the state still reads, without number or reason
	}
	view.Link = integrationsDomain.ReadWhatsAppLink(status, statusErr, instance)
	view.CanFill = view.Link.CanFill(conn.WhatsAppShopPhoneE164)
	view.NumberDiffers = view.Link.Differs(conn.WhatsAppShopPhoneE164)
	return view, nil
}

// SetWhatsAppGatewayKeyUseCase stores (or, empty, removes) the gateway's
// optional admin key, encrypted. The key never goes into an event.
type SetWhatsAppGatewayKeyUseCase struct {
	db               *gorm.DB
	connRepo         integrationsDomain.ConnectionRepository
	encryptionSecret string
	outbox           eventrecord.Enqueuer
}

func NewSetWhatsAppGatewayKeyUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository, encryptionSecret string, outbox eventrecord.Enqueuer) *SetWhatsAppGatewayKeyUseCase {
	return &SetWhatsAppGatewayKeyUseCase{db: db, connRepo: connRepo, encryptionSecret: encryptionSecret, outbox: outbox}
}

// gatewayKeyRemoved stands in for a removed key in the event's changes.
const gatewayKeyRemoved = "removed"

func (uc *SetWhatsAppGatewayKeyUseCase) Execute(ctx context.Context, connectionID, adminKey string) (*integrationsDomain.Connection, error) {
	encrypted := ""
	if adminKey != "" {
		var err error
		if encrypted, err = crypto.Encrypt(uc.encryptionSecret, adminKey); err != nil {
			return nil, fmt.Errorf("setWhatsAppGatewayKey: encrypt: %w", err)
		}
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
		existing.WhatsAppGatewayAdminKeyEncrypted = encrypted
		existing.UpdatedAt = time.Now()
		if err := uc.connRepo.Update(ctx, existing); err != nil {
			return err
		}
		result = existing
		change := secretChanged
		if adminKey == "" {
			change = gatewayKeyRemoved
		}
		return recordConnectionUpdated(ctx, uc.outbox, *existing, eventrecord.NewChanges().Set("gateway_admin_key", nil, change))
	})
	if err != nil {
		if errors.Is(err, integrationsDomain.ErrNotWhatsAppConnection) || errors.Is(err, integrationsDomain.ErrConnectionNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("setWhatsAppGatewayKey: %w", err)
	}
	return result, nil
}
