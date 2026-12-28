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

// contactPreferenceCustomers is the customer repository narrowed to what
// SetContactPreferenceUseCase needs.
type contactPreferenceCustomers interface {
	FindByID(ctx context.Context, id string) (*customersDomain.Customer, error)
	Update(ctx context.Context, c *customersDomain.Customer) error
}

// SetContactPreferenceUseCase sets how a customer wants to be told about
// their shipments (#344), keeping the change in their contact history.
type SetContactPreferenceUseCase struct {
	db        *gorm.DB
	customers contactPreferenceCustomers
	changes   customersDomain.ContactChangeRepository
	outbox    eventrecord.Enqueuer
	now       func() time.Time
}

func NewSetContactPreferenceUseCase(db *gorm.DB, customers contactPreferenceCustomers, changes customersDomain.ContactChangeRepository, outbox eventrecord.Enqueuer) *SetContactPreferenceUseCase {
	return &SetContactPreferenceUseCase{db: db, customers: customers, changes: changes, outbox: outbox, now: time.Now}
}

// Execute sets customerID's tracking channel. Setting the one it has
// changes nothing and records nothing. actor is who made the change.
func (uc *SetContactPreferenceUseCase) Execute(ctx context.Context, customerID, channel, actor string) (*customersDomain.Customer, error) {
	ch, err := customersDomain.ParseTrackingChannel(channel)
	if err != nil {
		return nil, fmt.Errorf("setContactPreference: %w", err)
	}
	var out customersDomain.Customer
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		c, err := uc.customers.FindByID(ctx, customerID)
		if err != nil {
			return err
		}
		before := c.TrackingChannel
		if before == ch {
			out = *c
			return nil
		}
		now := uc.now()
		c.TrackingChannel, c.DateModified = ch, now
		if err := uc.customers.Update(ctx, c); err != nil {
			return err
		}
		if err := uc.changes.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: customersDomain.ContactFieldTrackingChannel,
			OldValue: string(before), NewValue: string(ch), Actor: actor, CreatedAt: now}); err != nil {
			return err
		}
		out = *c
		return eventrecord.Record(ctx, uc.outbox, events.CustomerContactPreferenceChanged, c.ID,
			eventrecord.NewChanges().Set(customersDomain.ContactFieldTrackingChannel, string(before), string(ch)))
	})
	if err != nil {
		return nil, fmt.Errorf("setContactPreference: %w", err)
	}
	return &out, nil
}

// ListContactChangesUseCase reads a customer's contact history.
type ListContactChangesUseCase struct {
	db        *gorm.DB
	customers contactPreferenceCustomers
	changes   customersDomain.ContactChangeRepository
}

func NewListContactChangesUseCase(db *gorm.DB, customers contactPreferenceCustomers, changes customersDomain.ContactChangeRepository) *ListContactChangesUseCase {
	return &ListContactChangesUseCase{db: db, customers: customers, changes: changes}
}

// Execute is customerID's contact changes, newest first.
func (uc *ListContactChangesUseCase) Execute(ctx context.Context, customerID string) ([]customersDomain.ContactChange, error) {
	var out []customersDomain.ContactChange
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if _, err := uc.customers.FindByID(ctx, customerID); err != nil {
			return err
		}
		var err error
		out, err = uc.changes.ListByCustomer(ctx, customerID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listContactChanges: %w", err)
	}
	return out, nil
}
