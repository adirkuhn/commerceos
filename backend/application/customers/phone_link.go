package customers

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// PhoneLink is a confirmation link for a customer: opened on their phone,
// WhatsApp writes Text to the shop's number; sending it confirms the
// number it comes from.
type PhoneLink struct {
	VerificationID string
	URL            string
	Text           string
	ExpiresAt      time.Time
	// SalesOrderID is the order the link was asked for with; nil none.
	SalesOrderID *string
}

// CreatePhoneLinkUseCase makes a WhatsApp confirmation link for a customer
// (#344): the customer sends one message, nobody types a code.
type CreatePhoneLinkUseCase struct{ d PhoneDeps }

func NewCreatePhoneLinkUseCase(d PhoneDeps) *CreatePhoneLinkUseCase {
	return &CreatePhoneLinkUseCase{d: d}
}

// PhoneLinkOptions are what a link does besides confirming the number.
type PhoneLinkOptions struct {
	// TrackingChannel is set once the number is confirmed (#374); empty
	// leaves the customer's choice as it is.
	TrackingChannel customersDomain.TrackingChannel
	// SalesOrderID is the order the link was asked for with: the replies
	// about the number go in its language (#386). Nil: none.
	SalesOrderID *string
}

// Execute makes a link for customerID. The shop's WhatsApp number must be
// set on its WhatsApp connection.
func (uc *CreatePhoneLinkUseCase) Execute(ctx context.Context, customerID string) (*PhoneLink, error) {
	return uc.ExecuteWith(ctx, customerID, PhoneLinkOptions{})
}

// ExecuteWith makes a link for customerID that also does opts once it
// confirms the number. At most PhoneLinksPerCustomer links are made for
// one customer in an hour.
func (uc *CreatePhoneLinkUseCase) ExecuteWith(ctx context.Context, customerID string, opts PhoneLinkOptions) (*PhoneLink, error) {
	channel, err := customersDomain.ParseLinkTrackingChannel(string(opts.TrackingChannel))
	if err != nil {
		return nil, fmt.Errorf("createPhoneLink: %w", err)
	}
	shop, err := uc.d.Shop.ShopNumber(ctx)
	if err != nil {
		return nil, fmt.Errorf("createPhoneLink: %w", err)
	}
	var out PhoneLink
	err = tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		c, err := uc.d.Customers.FindByID(ctx, customerID)
		if err != nil {
			return err
		}
		now := uc.d.now()
		made, err := uc.d.Verifications.CountLinksSince(ctx, c.ID, now.Add(-customersDomain.PhoneCodeWindow))
		if err != nil {
			return err
		}
		if err := customersDomain.PhoneLinkAllowed(made); err != nil {
			return err
		}
		v, token, err := customersDomain.NewPhoneLink(c.ID, now)
		if err != nil {
			return err
		}
		v.TrackingChannel, v.SalesOrderID = channel, opts.SalesOrderID
		if err := uc.d.Verifications.Create(ctx, &v); err != nil {
			return err
		}
		out = PhoneLink{VerificationID: v.ID, URL: customersDomain.PhoneLinkURL(shop, token), Text: customersDomain.PhoneLinkText(token),
			ExpiresAt: v.ExpiresAt, SalesOrderID: v.SalesOrderID}
		return eventrecord.Record(ctx, uc.d.Outbox, events.CustomerPhoneLinkCreated, c.ID, eventrecord.Data{"verification_id": v.ID})
	})
	if err != nil {
		return nil, fmt.Errorf("createPhoneLink: %w", err)
	}
	return &out, nil
}

// LinkActor is who confirms a number by link: the customer themselves.
const LinkActor = "customer:whatsapp"

// ConfirmPhoneFromMessageUseCase reads a WhatsApp message the shop got:
// if it carries a confirmation link's token, the number it comes from
// becomes the link's customer's confirmed number (#344).
type ConfirmPhoneFromMessageUseCase struct{ d PhoneDeps }

func NewConfirmPhoneFromMessageUseCase(d PhoneDeps) *ConfirmPhoneFromMessageUseCase {
	return &ConfirmPhoneFromMessageUseCase{d: d}
}

// Execute handles text sent from phone (E.164, no '+') for the tenant in
// ctx. handled is false when the message is no confirmation; otherwise
// reply is the answer to send.
func (uc *ConfirmPhoneFromMessageUseCase) Execute(ctx context.Context, phone, text string) (reply string, handled bool, err error) {
	token, ok := customersDomain.ParsePhoneLinkText(text)
	if !ok {
		return "", false, nil
	}
	answer := customersDomain.PhoneLinkInvalid
	var language string
	err = tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		v, err := uc.d.Verifications.FindLink(ctx, customersDomain.HashPhoneLinkToken(token))
		if errors.Is(err, customersDomain.ErrPhoneVerificationNotFound) {
			// No link names a customer: the sender's number may (#386).
			sender, err := uc.d.Customers.FindByPhoneE164(ctx, phone)
			if err != nil {
				return err
			}
			language, err = uc.d.replyLanguage(ctx, sender, nil)
			return err
		}
		if err != nil {
			return err
		}
		c, err := uc.d.Customers.FindByID(ctx, v.CustomerID)
		if err != nil {
			return err
		}
		if language, err = uc.d.replyLanguage(ctx, c, v.SalesOrderID); err != nil {
			return err
		}
		now := uc.d.now()
		if err := v.ConfirmFrom(phone, now); err != nil {
			return nil // used or expired: the customer is told
		}
		if err := uc.d.inUse(ctx, phone, c.ID); errors.Is(err, customersDomain.ErrPhoneInUse) {
			answer = customersDomain.PhoneLinkNumberInUse
			return nil
		} else if err != nil {
			return err
		}
		if err := uc.d.Verifications.Save(ctx, v); err != nil {
			return err
		}
		before := c.PhoneE164
		c.ConfirmPhone(phone, now)
		c.DateModified = now
		if err := uc.d.Customers.Update(ctx, c); err != nil {
			return err
		}
		if err := uc.d.Changes.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: customersDomain.ContactFieldPhone,
			OldValue: before, NewValue: phone, Actor: LinkActor, CreatedAt: now}); err != nil {
			return err
		}
		answer = customersDomain.PhoneLinkConfirmed
		if err := eventrecord.Record(ctx, uc.d.Outbox, events.CustomerPhoneConfirmed, c.ID, eventrecord.Data{"verification_id": v.ID, "method": v.Method}); err != nil {
			return err
		}
		return uc.setTracking(ctx, c, v.TrackingChannel, now)
	})
	if err != nil {
		return "", true, fmt.Errorf("confirmPhoneFromMessage: %w", err)
	}
	return answer.Text(language), true, nil
}

// setTracking sets the channel the link carried, now that the number is
// confirmed (#374): the customer chose it on the shop's site.
func (uc *ConfirmPhoneFromMessageUseCase) setTracking(ctx context.Context, c *customersDomain.Customer, ch customersDomain.TrackingChannel, now time.Time) error {
	before := c.TrackingChannel
	if ch == "" || ch == before {
		return nil
	}
	c.TrackingChannel, c.DateModified = ch, now
	if err := uc.d.Customers.Update(ctx, c); err != nil {
		return err
	}
	if err := uc.d.Changes.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: customersDomain.ContactFieldTrackingChannel,
		OldValue: string(before), NewValue: string(ch), Actor: LinkActor, CreatedAt: now}); err != nil {
		return err
	}
	return eventrecord.Record(ctx, uc.d.Outbox, events.CustomerContactPreferenceChanged, c.ID,
		eventrecord.NewChanges().Set(customersDomain.ContactFieldTrackingChannel, string(before), string(ch)))
}

// StopWhatsAppByMessageUseCase reads a WhatsApp message the shop got: STOP
// from a customer's confirmed number stops WhatsApp messages to them.
type StopWhatsAppByMessageUseCase struct {
	d    PhoneDeps
	stop *StopWhatsAppUseCase
}

func NewStopWhatsAppByMessageUseCase(d PhoneDeps) *StopWhatsAppByMessageUseCase {
	return &StopWhatsAppByMessageUseCase{d: d, stop: NewStopWhatsAppUseCase(d)}
}

// Execute handles text sent from phone for the tenant in ctx; handled is
// false when it is no STOP, or the number is no customer's confirmed one.
func (uc *StopWhatsAppByMessageUseCase) Execute(ctx context.Context, phone, text string) (reply string, handled bool, err error) {
	if !customersDomain.IsStopText(text) {
		return "", false, nil
	}
	var c *customersDomain.Customer
	var language string
	err = tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		if c, err = uc.d.Customers.FindByPhoneE164(ctx, phone); err != nil || c == nil {
			return err
		}
		language, err = uc.d.replyLanguage(ctx, c, nil)
		return err
	})
	if err != nil {
		return "", false, fmt.Errorf("stopWhatsAppByMessage: %w", err)
	}
	if c == nil || !c.PhoneConfirmed() {
		return "", false, nil
	}
	if _, err := uc.stop.Execute(ctx, c.ID, LinkActor); err != nil {
		return "", true, fmt.Errorf("stopWhatsAppByMessage: %w", err)
	}
	return customersDomain.WhatsAppStoppedText(language), true, nil
}
