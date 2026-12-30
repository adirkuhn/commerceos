package customers

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// CustomerLanguageUseCase changes customers' one language (documents and
// messages, domain/customers.LanguageSetter): staff setting it for many
// customers at once, and an order placed in a language filling in a
// customer that has none. Each change records customers.customer.updated
// (changes: document_language; data: reason).
type CustomerLanguageUseCase struct {
	db        *gorm.DB
	languages customersDomain.LanguageSetter
	outbox    eventrecord.Enqueuer
}

func NewCustomerLanguageUseCase(db *gorm.DB, languages customersDomain.LanguageSetter, outbox eventrecord.Enqueuer) *CustomerLanguageUseCase {
	return &CustomerLanguageUseCase{db: db, languages: languages, outbox: outbox}
}

// Set gives each of ids language ("" goes back to the shop's) and
// returns the customers whose language changed; an id that is no
// customer is skipped.
func (uc *CustomerLanguageUseCase) Set(ctx context.Context, ids []string, language string) ([]string, error) {
	return uc.set(ctx, ids, language, eventrecord.Data{"reason": customersDomain.LanguageSetByStaff})
}

// RememberFromMessage makes language customer customerID's language:
// staff chose it for a message about order orderID and asked to remember
// it -- replacing the one the customer had, as staff setting it does. A
// guest or no language changes nothing.
func (uc *CustomerLanguageUseCase) RememberFromMessage(ctx context.Context, customerID, orderID, language string) error {
	if customerID == "" || language == "" {
		return nil
	}
	_, err := uc.set(ctx, []string{customerID}, language,
		eventrecord.Data{"reason": customersDomain.LanguageFromMessage, "sales_order_id": orderID})
	return err
}

func (uc *CustomerLanguageUseCase) set(ctx context.Context, ids []string, language string, data eventrecord.Data) ([]string, error) {
	if !customersDomain.ValidLanguage(language) {
		return nil, fmt.Errorf("setCustomerLanguages: %w", customersDomain.ErrInvalidDocumentLanguage)
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 {
		return nil, nil
	}
	var changed []string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		changes, err := uc.languages.SetLanguages(ctx, ids, language)
		if err != nil {
			return err
		}
		for _, c := range changes {
			if err := eventrecord.Record(ctx, uc.outbox, events.CustomerUpdated, c.ID,
				eventrecord.NewChanges().Set("document_language", c.Before, language), data); err != nil {
				return err
			}
			changed = append(changed, c.ID)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("setCustomerLanguages: %w", err)
	}
	return changed, nil
}

// FromOrder makes the language of order orderID -- placed in it, or
// chosen for it in the shop later -- customer customerID's, unless staff
// set theirs by hand (#386). A guest order, or an order whose language is
// unknown, changes nothing.
func (uc *CustomerLanguageUseCase) FromOrder(ctx context.Context, customerID, orderID, language string) error {
	if customerID == "" || language == "" || !customersDomain.ValidLanguage(language) {
		return nil
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, changed, err := uc.languages.FollowOrderLanguage(ctx, customerID, language)
		if err != nil || !changed {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CustomerUpdated, customerID,
			eventrecord.NewChanges().Set("document_language", before, language),
			eventrecord.Data{"reason": customersDomain.LanguageFromOrder, "sales_order_id": orderID})
	})
	if err != nil {
		return fmt.Errorf("fillCustomerLanguageFromOrder: %w", err)
	}
	return nil
}
