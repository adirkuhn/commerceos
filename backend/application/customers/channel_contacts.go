package customers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// byEmail finds the customer with an email (nil when none), or by id.
type byEmail interface {
	FindByEmail(ctx context.Context, email string) (*customersDomain.Customer, error)
	FindByID(ctx context.Context, id string) (*customersDomain.Customer, error)
}

// orderCustomers is who an order belongs to (oms, by its number).
type orderCustomers interface {
	// OwnerOfOrder is the order numbered number and its customer (""
	// for a guest order); nil when there is no such order.
	OwnerOfOrder(ctx context.Context, number string) (*OrderOwner, error)
}

// OrderOwner is an order and the customer it belongs to.
type OrderOwner struct {
	OrderID    string
	CustomerID string
}

// missingOrders imports, on demand, a shop order not here yet (#384).
type missingOrders interface {
	// FetchOrder reports whether the order numbered number (externalOrderID
	// its shop's own id, when known) is here now.
	FetchOrder(ctx context.Context, number, externalOrderID string) bool
}

type preferenceSetter interface {
	Execute(ctx context.Context, customerID, channel, actor string) (*customersDomain.Customer, error)
}

type emailChangeRequester interface {
	Execute(ctx context.Context, customerID, email, requestedBy string) (*customersDomain.EmailChange, error)
}

type phoneLinkMaker interface {
	ExecuteWith(ctx context.Context, customerID string, opts PhoneLinkOptions) (*PhoneLink, error)
}

type whatsAppStopper interface {
	Execute(ctx context.Context, customerID, actor string) (*customersDomain.Customer, error)
}

// ChannelContactDeps is what the contact API for a shop's server needs.
type ChannelContactDeps struct {
	DB        *gorm.DB
	Customers byEmail
	// Orders names the customer of an order, for a WhatsApp link asked
	// for with an order number (two customers may share an email).
	Orders orderCustomers
	// MissingOrders, when set, fetches an order Orders does not know yet
	// from the shop: a customer asks for their link right after paying,
	// before the scheduled import came by (#384).
	MissingOrders missingOrders
	Preference    preferenceSetter
	EmailChange   emailChangeRequester
	PhoneLink     phoneLinkMaker
	Stop          whatsAppStopper
	// Shop says the shop can make WhatsApp links at all.
	Shop whatsAppShop
	// Mail sends a WhatsApp link to the customer's own address.
	Mail messaging.Client
	// Languages are what the link email's language is chosen from (#386);
	// nil: the customer's own.
	Languages replyLanguageSource
	// Emails writes the link email from the shop's Message Center
	// template (#409).
	Emails appmc.Composer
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

// LinkRequest names the customer a WhatsApp confirmation link is for, and
// what it does once it confirms their number (#374).
type LinkRequest struct {
	Email string
	// OrderNumber, when given, picks the order's customer among those with
	// Email; an order of a customer without Email names no one.
	OrderNumber string
	// ExternalOrderID is the shop's own id of that order, when the shop's
	// order numbers differ from it: an order not here yet is read by it.
	ExternalOrderID string
	// TrackingChannel (whatsapp or both) is set once the number is
	// confirmed; empty leaves the customer's choice as it is.
	TrackingChannel string
}

// SendWhatsAppLink emails the customer a WhatsApp confirmation link, to
// their own address: the link is never in the answer, and nothing in the
// answer tells whether the email is a customer's (too many links for one
// customer included).
func (s *ChannelContacts) SendWhatsAppLink(ctx context.Context, req LinkRequest) error {
	c, link, err := s.makeLink(ctx, req)
	if errors.Is(err, customersDomain.ErrPhoneLinkRateLimited) {
		return nil
	}
	if err != nil || link == nil {
		return wrapChannel("SendWhatsAppLink", err)
	}
	language, err := s.mailLanguage(ctx, c, link.SalesOrderID)
	if err != nil {
		return wrapChannel("SendWhatsAppLink", err)
	}
	// Kept without its working link: it confirms the customer's number.
	msg, err := appmc.SelfSentEmail(ctx, s.d.Emails, mcDomain.DefaultWhatsAppLink, locale.Of(language), c.Email, map[string]any{
		"customer_first_name": c.FirstName, "link": link.URL, "hours": int(customersDomain.PhoneLinkTTL / time.Hour),
	}, "link")
	if err != nil {
		return wrapChannel("SendWhatsAppLink", err)
	}
	msg.Kept.CustomerID = c.ID
	return wrapChannel("SendWhatsAppLink", s.d.Mail.Send(ctx, msg))
}

// mailLanguage is the language the link email to c goes in, for the link
// of order orderID when given (#386).
func (s *ChannelContacts) mailLanguage(ctx context.Context, c *customersDomain.Customer, orderID *string) (string, error) {
	if s.d.Languages == nil {
		return replyLanguageOf(ctx, nil, c, orderID)
	}
	var language string
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		language, err = replyLanguageOf(ctx, s.d.Languages, c, orderID)
		return err
	})
	return language, err
}

// WhatsAppLink makes the link for the shop's own server to send the
// customer to (#374): nothing is emailed. Nil when no customer matches.
// The caller must have proven the person controls the email.
func (s *ChannelContacts) WhatsAppLink(ctx context.Context, req LinkRequest) (*PhoneLink, error) {
	_, link, err := s.makeLink(ctx, req)
	if err != nil {
		return nil, wrapChannel("WhatsAppLink", err)
	}
	return link, nil
}

// makeLink checks the request, then makes a link for the customer it
// names; no customer and no link when it names none.
func (s *ChannelContacts) makeLink(ctx context.Context, req LinkRequest) (*customersDomain.Customer, *PhoneLink, error) {
	channel, err := customersDomain.ParseLinkTrackingChannel(req.TrackingChannel)
	if err != nil {
		return nil, nil, err
	}
	address, err := customersDomain.NormalizeEmail(req.Email)
	if err != nil {
		return nil, nil, err
	}
	if _, err := s.d.Shop.ShopNumber(ctx); err != nil {
		return nil, nil, err
	}
	c, orderID, err := s.linkCustomer(ctx, address, strings.TrimSpace(req.OrderNumber), strings.TrimSpace(req.ExternalOrderID))
	if err != nil || c == nil {
		return nil, nil, err
	}
	link, err := s.d.PhoneLink.ExecuteWith(ctx, c.ID, PhoneLinkOptions{TrackingChannel: channel, SalesOrderID: orderID})
	if err != nil {
		return nil, nil, err
	}
	return c, link, nil
}

// linkCustomer is the customer with address, or with orderNumber's
// customer when given, with that order's id; nil when none. An order not
// here yet is fetched from the shop once, and its customer checked the
// same way.
func (s *ChannelContacts) linkCustomer(ctx context.Context, address, orderNumber, externalOrderID string) (*customersDomain.Customer, *string, error) {
	if orderNumber == "" {
		c, err := s.find(ctx, address)
		return c, nil, err
	}
	c, owner, err := s.orderCustomer(ctx, address, orderNumber)
	if err != nil || owner != nil || s.d.MissingOrders == nil {
		return c, orderOf(owner), err
	}
	if !s.d.MissingOrders.FetchOrder(ctx, orderNumber, externalOrderID) {
		return nil, nil, nil
	}
	c, owner, err = s.orderCustomer(ctx, address, orderNumber)
	return c, orderOf(owner), err
}

// orderOf is the id of owner's order; nil for none.
func orderOf(owner *OrderOwner) *string {
	if owner == nil {
		return nil
	}
	return &owner.OrderID
}

// orderCustomer is the customer of the order numbered orderNumber when
// their email is address (else nil), and the order (nil when not here).
func (s *ChannelContacts) orderCustomer(ctx context.Context, address, orderNumber string) (*customersDomain.Customer, *OrderOwner, error) {
	var c *customersDomain.Customer
	var owner *OrderOwner
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		owner, err = s.d.Orders.OwnerOfOrder(ctx, orderNumber)
		if err != nil || owner == nil || owner.CustomerID == "" {
			return err
		}
		found, err := s.d.Customers.FindByID(ctx, owner.CustomerID)
		if errors.Is(err, customersDomain.ErrCustomerNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if mail, err := customersDomain.NormalizeEmail(found.Email); err == nil && mail == address {
			c = found
		}
		return nil
	})
	return c, owner, err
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
