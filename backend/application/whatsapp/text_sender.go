package whatsapp

import (
	"context"
	"fmt"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// connectionLister is the connection repository narrowed to point of use.
type connectionLister interface {
	ListByTenant(ctx context.Context) ([]integrationsDomain.Connection, error)
}

// TextSender sends one WhatsApp text for the tenant in ctx, through its
// WhatsApp connection (test mode included): a one-time code (#344).
type TextSender struct {
	db               *gorm.DB
	conns            connectionLister
	factory          integrationsDomain.EvolutionAPIClientFactory
	encryptionSecret string
}

func NewTextSender(db *gorm.DB, conns connectionLister, factory integrationsDomain.EvolutionAPIClientFactory, encryptionSecret string) *TextSender {
	return &TextSender{db: db, conns: conns, factory: factory, encryptionSecret: encryptionSecret}
}

func (s *TextSender) connection(ctx context.Context) (*integrationsDomain.Connection, error) {
	var conn *integrationsDomain.Connection
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		conns, err := s.conns.ListByTenant(ctx)
		if err != nil {
			return err
		}
		conn = findWhatsAppConnection(conns)
		return nil
	})
	return conn, err
}

// Connected says the shop can send WhatsApp messages.
func (s *TextSender) Connected(ctx context.Context) (bool, error) {
	conn, err := s.connection(ctx)
	if err != nil {
		return false, fmt.Errorf("whatsappTextSender: %w", err)
	}
	return conn != nil, nil
}

// SendText sends body to phone; customers.ErrWhatsAppNotConnected without
// a WhatsApp connection.
func (s *TextSender) SendText(ctx context.Context, phone, body string) error {
	conn, err := s.connection(ctx)
	if err != nil {
		return fmt.Errorf("whatsappTextSender: %w", err)
	}
	if conn == nil {
		return customersDomain.ErrWhatsAppNotConnected
	}
	client, err := buildEvolutionClient(s.factory, s.encryptionSecret, *conn)
	if err != nil {
		return fmt.Errorf("whatsappTextSender: %w", err)
	}
	if err := client.SendText(ctx, phone, body); err != nil {
		return fmt.Errorf("whatsappTextSender: send: %w", err)
	}
	return nil
}

// ShopNumber is the shop's own WhatsApp number, the one customers write
// to; customers.ErrWhatsAppShopNumberMissing until it is set on the
// connection (customers.ErrWhatsAppNotConnected without one).
func (s *TextSender) ShopNumber(ctx context.Context) (string, error) {
	conn, err := s.connection(ctx)
	if err != nil {
		return "", fmt.Errorf("whatsappTextSender: %w", err)
	}
	if conn == nil {
		return "", customersDomain.ErrWhatsAppNotConnected
	}
	if conn.WhatsAppShopPhoneE164 == nil || *conn.WhatsAppShopPhoneE164 == "" {
		return "", customersDomain.ErrWhatsAppShopNumberMissing
	}
	return *conn.WhatsAppShopPhoneE164, nil
}
