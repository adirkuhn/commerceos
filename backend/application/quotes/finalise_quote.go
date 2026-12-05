package quotes

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// FinaliseQuoteUseCase makes a draft quote final: it takes the shop's next
// quote number. A number is taken only once the draft passes its checks.
type FinaliseQuoteUseCase struct {
	db      *gorm.DB
	repo    quotes.Repository
	outbox  eventrecord.Enqueuer
	senders senderDefaults
	fields  requiredFields
}

// requiredFields checks, in the caller's transaction, that a record has
// the shop's required custom fields filled in (application/customfields).
type requiredFields interface {
	Check(ctx context.Context, entity customfields.Entity, entityID, lang string) error
}

// WithCustomFields refuses to make a quote final while a required custom
// field is empty.
func (uc *FinaliseQuoteUseCase) WithCustomFields(r requiredFields) *FinaliseQuoteUseCase {
	uc.fields = r
	return uc
}

// senderDefaults is the sender identity of the workflow a document for
// a customer follows, in the caller's transaction
// (application/senders.Defaults).
type senderDefaults interface {
	ForCustomer(ctx context.Context, customerID *string) (*string, error)
}

// WithSenders fixes the sender identity a quote is made final with: its
// own pick, else its workflow's. Without it a quote without its own pick
// goes out as the company.
func (uc *FinaliseQuoteUseCase) WithSenders(d senderDefaults) *FinaliseQuoteUseCase {
	uc.senders = d
	return uc
}

func NewFinaliseQuoteUseCase(db *gorm.DB, repo quotes.Repository, outbox eventrecord.Enqueuer) *FinaliseQuoteUseCase {
	return &FinaliseQuoteUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *FinaliseQuoteUseCase) Execute(ctx context.Context, id string) (*quotes.Quote, error) {
	var q *quotes.Quote
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if q, err = uc.repo.FindByID(ctx, id); err != nil {
			return err
		}
		if err := q.CanFinalise(); err != nil {
			return err
		}
		if uc.fields != nil {
			if err := uc.fields.Check(ctx, customfields.Quote, q.ID, ""); err != nil {
				return err
			}
		}
		var workflowSender *string
		if uc.senders != nil && q.SenderIdentityID == nil {
			if workflowSender, err = uc.senders.ForCustomer(ctx, q.CustomerID()); err != nil {
				return err
			}
		}
		q.FixSender(workflowSender)
		number, err := uc.repo.NextNumber(ctx, q.TenantID)
		if err != nil {
			return err
		}
		if err := q.Finalise(number, time.Now().UTC()); err != nil {
			return err
		}
		if err := uc.repo.Update(ctx, q); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.QuoteFinalised, q.ID, eventrecord.Data{
			"number": q.Number, "reference": quotes.Reference(q.Number), "total_minor_units": q.Total(), "currency_code": q.CurrencyCode,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("finaliseQuote: %w", err)
	}
	return q, nil
}
