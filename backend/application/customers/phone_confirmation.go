package customers

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// whatsAppTexts sends a WhatsApp text for the tenant in ctx
// (application/whatsapp.TextSender).
type whatsAppTexts interface {
	Connected(ctx context.Context) (bool, error)
	SendText(ctx context.Context, phone, body string) error
}

// whatsAppShop is the shop's own WhatsApp number, the one customers
// write to (application/whatsapp.TextSender).
type whatsAppShop interface {
	ShopNumber(ctx context.Context) (string, error)
}

// phoneCustomers is the customer repository narrowed to point of use.
type phoneCustomers interface {
	FindByID(ctx context.Context, id string) (*customersDomain.Customer, error)
	FindByPhoneE164(ctx context.Context, phone string) (*customersDomain.Customer, error)
	Update(ctx context.Context, c *customersDomain.Customer) error
}

// PhoneDeps is what the WhatsApp number use cases share.
type PhoneDeps struct {
	DB            *gorm.DB
	Customers     phoneCustomers
	Verifications customersDomain.PhoneVerificationRepository
	Changes       customersDomain.ContactChangeRepository
	WhatsApp      whatsAppTexts
	Shop          whatsAppShop
	Outbox        eventrecord.Enqueuer
	// Languages are the orders' and the shop's languages the replies about
	// the number go in (#386); nil: the customer's own language only.
	Languages replyLanguageSource
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// replyLanguageSource reads, in the caller's tenant transaction, the
// languages a reply about a customer's number may go in; "" unknown.
type replyLanguageSource interface {
	OrderLanguage(ctx context.Context, orderID string) (string, error)
	LatestOrderLanguage(ctx context.Context, customerID string) (string, error)
	ShopLanguage(ctx context.Context) (string, error)
}

// replyLanguage is the language a reply to customer c (nil: no customer
// known) goes in, for the link of order orderID when given (#386):
// customersDomain.ReplyLanguages. Runs in the caller's tenant transaction.
func (d PhoneDeps) replyLanguage(ctx context.Context, c *customersDomain.Customer, orderID *string) (string, error) {
	return replyLanguageOf(ctx, d.Languages, c, orderID)
}

func replyLanguageOf(ctx context.Context, src replyLanguageSource, c *customersDomain.Customer, orderID *string) (string, error) {
	var l customersDomain.ReplyLanguages
	if c != nil {
		l.Customer = c.Invoicing.Language
	}
	if src == nil {
		return l.Resolve(), nil
	}
	var err error
	if orderID != nil {
		if l.LinkOrder, err = src.OrderLanguage(ctx, *orderID); err != nil {
			return "", err
		}
	}
	if c != nil {
		if l.LatestOrder, err = src.LatestOrderLanguage(ctx, c.ID); err != nil {
			return "", err
		}
	}
	if l.Shop, err = src.ShopLanguage(ctx); err != nil {
		return "", err
	}
	return l.Resolve(), nil
}

func (d PhoneDeps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// inUse says phone belongs to a customer other than customerID.
func (d PhoneDeps) inUse(ctx context.Context, phone, customerID string) error {
	other, err := d.Customers.FindByPhoneE164(ctx, phone)
	if err != nil {
		return err
	}
	if other != nil && other.ID != customerID {
		return customersDomain.ErrPhoneInUse
	}
	return nil
}

// SendPhoneCodeUseCase sends a one-time code by WhatsApp to the number a
// customer gives, to confirm it is theirs (#344).
type SendPhoneCodeUseCase struct{ d PhoneDeps }

func NewSendPhoneCodeUseCase(d PhoneDeps) *SendPhoneCodeUseCase { return &SendPhoneCodeUseCase{d: d} }

// Execute sends a code for customerID to phone (as typed). The number
// must have its country code, be no other customer's, and not have had
// too many codes in the last hour.
func (uc *SendPhoneCodeUseCase) Execute(ctx context.Context, customerID, phone string) (*customersDomain.PhoneVerification, error) {
	number, err := customersDomain.NormalizePhoneE164(phone)
	if err != nil {
		return nil, fmt.Errorf("sendPhoneCode: %w", err)
	}
	connected, err := uc.d.WhatsApp.Connected(ctx)
	if err != nil {
		return nil, fmt.Errorf("sendPhoneCode: %w", err)
	}
	if !connected {
		return nil, fmt.Errorf("sendPhoneCode: %w", customersDomain.ErrWhatsAppNotConnected)
	}
	var v customersDomain.PhoneVerification
	var code, language string
	err = tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		c, err := uc.d.Customers.FindByID(ctx, customerID)
		if err != nil {
			return err
		}
		if err := uc.d.inUse(ctx, number, c.ID); err != nil {
			return err
		}
		now := uc.d.now()
		toNumber, forCustomer, err := uc.d.Verifications.CountSince(ctx, number, c.ID, now.Add(-customersDomain.PhoneCodeWindow))
		if err != nil {
			return err
		}
		if err := customersDomain.PhoneCodeAllowed(toNumber, forCustomer); err != nil {
			return err
		}
		if v, code, err = customersDomain.NewPhoneVerification(c.ID, number, now); err != nil {
			return err
		}
		if err := uc.d.Verifications.Create(ctx, &v); err != nil {
			return err
		}
		if language, err = uc.d.replyLanguage(ctx, c, nil); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.d.Outbox, events.CustomerPhoneCodeSent, c.ID, eventrecord.Data{"verification_id": v.ID})
	})
	if err != nil {
		return nil, fmt.Errorf("sendPhoneCode: %w", err)
	}
	if err := uc.d.WhatsApp.SendText(ctx, number, customersDomain.PhoneCodeText(code, language)); err != nil {
		return nil, fmt.Errorf("sendPhoneCode: %w", err)
	}
	return &v, nil
}

// ConfirmPhoneUseCase takes the code the customer got: the number becomes
// their confirmed WhatsApp number.
type ConfirmPhoneUseCase struct{ d PhoneDeps }

func NewConfirmPhoneUseCase(d PhoneDeps) *ConfirmPhoneUseCase { return &ConfirmPhoneUseCase{d: d} }

// Execute confirms verificationID of customerID with code. A wrong code
// still counts as a try (it is saved before the error is returned).
func (uc *ConfirmPhoneUseCase) Execute(ctx context.Context, customerID, verificationID, code, actor string) (*customersDomain.Customer, error) {
	var out customersDomain.Customer
	var refused error
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		v, err := uc.d.Verifications.FindByID(ctx, verificationID)
		if err != nil {
			return err
		}
		if v.CustomerID != customerID {
			return customersDomain.ErrPhoneVerificationNotFound
		}
		now := uc.d.now()
		tried := v.Attempts
		if refused = v.Confirm(code, now); refused != nil {
			if v.Attempts != tried {
				return uc.d.Verifications.Save(ctx, v)
			}
			return nil
		}
		c, err := uc.d.Customers.FindByID(ctx, customerID)
		if err != nil {
			return err
		}
		if err := uc.d.inUse(ctx, v.PhoneE164, c.ID); err != nil {
			return err
		}
		if err := uc.d.Verifications.Save(ctx, v); err != nil {
			return err
		}
		before := c.PhoneE164
		c.ConfirmPhone(v.PhoneE164, now)
		c.DateModified = now
		if err := uc.d.Customers.Update(ctx, c); err != nil {
			return err
		}
		if err := uc.d.Changes.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: customersDomain.ContactFieldPhone,
			OldValue: before, NewValue: v.PhoneE164, Actor: actor, CreatedAt: now}); err != nil {
			return err
		}
		out = *c
		return eventrecord.Record(ctx, uc.d.Outbox, events.CustomerPhoneConfirmed, c.ID, eventrecord.Data{"verification_id": v.ID, "method": v.Method})
	})
	if err == nil {
		err = refused
	}
	if err != nil {
		return nil, fmt.Errorf("confirmPhone: %w", err)
	}
	return &out, nil
}

// StopWhatsAppUseCase is the customer asking for no more WhatsApp
// messages: their number is no longer used until confirmed again, and
// shipment updates go by email.
type StopWhatsAppUseCase struct{ d PhoneDeps }

func NewStopWhatsAppUseCase(d PhoneDeps) *StopWhatsAppUseCase { return &StopWhatsAppUseCase{d: d} }

// Execute stops WhatsApp for customerID. A customer not reached by
// WhatsApp is left as is.
func (uc *StopWhatsAppUseCase) Execute(ctx context.Context, customerID, actor string) (*customersDomain.Customer, error) {
	var out customersDomain.Customer
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		c, err := uc.d.Customers.FindByID(ctx, customerID)
		if err != nil {
			return err
		}
		if !c.PhoneConfirmed() {
			out = *c
			return nil
		}
		before := c.TrackingChannel
		now := uc.d.now()
		c.StopWhatsApp()
		c.DateModified = now
		if err := uc.d.Customers.Update(ctx, c); err != nil {
			return err
		}
		add := func(field, from, to string) error {
			return uc.d.Changes.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: field, OldValue: from, NewValue: to, Actor: actor, CreatedAt: now})
		}
		if err := add(customersDomain.ContactFieldWhatsApp, customersDomain.WhatsAppConfirmed, customersDomain.WhatsAppStopped); err != nil {
			return err
		}
		if before != c.TrackingChannel {
			if err := add(customersDomain.ContactFieldTrackingChannel, string(before), string(c.TrackingChannel)); err != nil {
				return err
			}
		}
		out = *c
		return eventrecord.Record(ctx, uc.d.Outbox, events.CustomerWhatsAppStopped, c.ID,
			eventrecord.NewChanges().Set(customersDomain.ContactFieldTrackingChannel, string(before), string(c.TrackingChannel)))
	})
	if err != nil {
		return nil, fmt.Errorf("stopWhatsApp: %w", err)
	}
	return &out, nil
}
