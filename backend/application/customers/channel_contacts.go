package customers

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// byEmail finds the customer with an email (nil when none).
type byEmail interface {
	FindByEmail(ctx context.Context, email string) (*customersDomain.Customer, error)
}

type preferenceSetter interface {
	Execute(ctx context.Context, customerID, channel, actor string) (*customersDomain.Customer, error)
}

type emailChangeRequester interface {
	Execute(ctx context.Context, customerID, email, requestedBy string) (*customersDomain.EmailChange, error)
}

type phoneLinkMaker interface {
	Execute(ctx context.Context, customerID string) (*PhoneLink, error)
}

type whatsAppStopper interface {
	Execute(ctx context.Context, customerID, actor string) (*customersDomain.Customer, error)
}

// ChannelContactDeps is what the contact API for a shop's server needs.
type ChannelContactDeps struct {
	DB          *gorm.DB
	Customers   byEmail
	Preference  preferenceSetter
	EmailChange emailChangeRequester
	PhoneLink   phoneLinkMaker
	Stop        whatsAppStopper
	// Shop says the shop can make WhatsApp links at all.
	Shop whatsAppShop
	// Mail sends a WhatsApp link to the customer's own address.
	Mail messaging.Client
}

// ContactView is what a shop's server may read of a customer's contact
// choices. An unknown email reads as a customer who never chose.
type ContactView struct {
	TrackingChannel   customersDomain.TrackingChannel
	WhatsAppConfirmed bool
}

// ChannelContacts reads and changes one customer's contact choices for a
// shop's server, the customer named by the email they sign in with
// (#344). No answer says whether the email is a customer's: an unknown
// one reads as a customer who never chose, and a change for it is
// accepted and does nothing.
type ChannelContacts struct{ d ChannelContactDeps }

func NewChannelContacts(d ChannelContactDeps) *ChannelContacts { return &ChannelContacts{d: d} }

// find is the customer with email; nil when there is none.
func (s *ChannelContacts) find(ctx context.Context, email string) (*customersDomain.Customer, error) {
	address, err := customersDomain.NormalizeEmail(email)
	if err != nil {
		return nil, err
	}
	var c *customersDomain.Customer
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		c, err = s.d.Customers.FindByEmail(ctx, address)
		return err
	})
	return c, err
}

func (s *ChannelContacts) Read(ctx context.Context, email string) (ContactView, error) {
	c, err := s.find(ctx, email)
	if err != nil {
		return ContactView{}, fmt.Errorf("channelContacts.Read: %w", err)
	}
	if c == nil {
		return ContactView{TrackingChannel: customersDomain.TrackingEmail}, nil
	}
	return ContactView{TrackingChannel: c.Tracking(), WhatsAppConfirmed: c.PhoneConfirmed()}, nil
}

func (s *ChannelContacts) SetTracking(ctx context.Context, email, channel, actor string) error {
	if _, err := customersDomain.ParseTrackingChannel(channel); err != nil {
		return fmt.Errorf("channelContacts.SetTracking: %w", err)
	}
	c, err := s.find(ctx, email)
	if err != nil || c == nil {
		return wrapChannel("SetTracking", err)
	}
	_, err = s.d.Preference.Execute(ctx, c.ID, channel, actor)
	return wrapChannel("SetTracking", err)
}

func (s *ChannelContacts) RequestEmailChange(ctx context.Context, email, newEmail, actor string) error {
	if _, err := customersDomain.NormalizeEmail(newEmail); err != nil {
		return fmt.Errorf("channelContacts.RequestEmailChange: %w", err)
	}
	c, err := s.find(ctx, email)
	if err != nil || c == nil {
		return wrapChannel("RequestEmailChange", err)
	}
	_, err = s.d.EmailChange.Execute(ctx, c.ID, newEmail, actor)
	if errors.Is(err, customersDomain.ErrEmailUnchanged) {
		return nil
	}
	return wrapChannel("RequestEmailChange", err)
}

// SendWhatsAppLink emails the customer a WhatsApp confirmation link, to
// their own address: the link is never in the answer.
func (s *ChannelContacts) SendWhatsAppLink(ctx context.Context, email string) error {
	if _, err := s.d.Shop.ShopNumber(ctx); err != nil {
		return fmt.Errorf("channelContacts.SendWhatsAppLink: %w", err)
	}
	c, err := s.find(ctx, email)
	if err != nil || c == nil {
		return wrapChannel("SendWhatsAppLink", err)
	}
	link, err := s.d.PhoneLink.Execute(ctx, c.ID)
	if err != nil {
		return wrapChannel("SendWhatsAppLink", err)
	}
	subject, body := customersDomain.PhoneLinkMail(link.URL, c.Invoicing.Language)
	err = s.d.Mail.Send(ctx, messaging.Message{Channel: messaging.ChannelEmail, To: c.Email, Subject: subject, Body: body,
		Kept: messaging.Kept{CustomerID: c.ID}})
	return wrapChannel("SendWhatsAppLink", err)
}

func (s *ChannelContacts) StopWhatsApp(ctx context.Context, email, actor string) error {
	c, err := s.find(ctx, email)
	if err != nil || c == nil {
		return wrapChannel("StopWhatsApp", err)
	}
	_, err = s.d.Stop.Execute(ctx, c.ID, actor)
	return wrapChannel("StopWhatsApp", err)
}

func wrapChannel(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("channelContacts.%s: %w", op, err)
}
