package newsletter

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/newsletter"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type SubscribeInput struct {
	SalesChannelID string
	Email          string
	Consent        bool
}

// SubscribeUseCase records a signup and emails a confirmation link. It
// behaves the same whether or not the address is already known (no way to
// probe who's subscribed); repeat signups are throttled per address.
type SubscribeUseCase struct{ deps Deps }

func NewSubscribeUseCase(deps Deps) *SubscribeUseCase { return &SubscribeUseCase{deps: deps} }

func (uc *SubscribeUseCase) Execute(ctx context.Context, in SubscribeInput) error {
	if !in.Consent {
		return fmt.Errorf("subscribe: %w", newsletter.ErrConsentRequired)
	}
	email, err := newsletter.NormalizeEmail(in.Email)
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	token, err := uc.deps.NewToken()
	if err != nil {
		return fmt.Errorf("subscribe: token: %w", err)
	}
	var send *newsletter.Subscriber
	var store Store
	err = tenant.WithTenant(ctx, uc.deps.DB, func(ctx context.Context) error {
		now := uc.deps.Now()
		existing, err := uc.deps.Repo.FindByEmail(ctx, email)
		if err != nil {
			return err
		}
		if existing == nil {
			unsub, err := uc.deps.NewToken()
			if err != nil {
				return err
			}
			s := newsletter.NewSubscriber(tenant.IDFromContext(ctx), in.SalesChannelID, email, token, unsub, now)
			if err := uc.deps.Repo.Create(ctx, &s); err != nil {
				return err
			}
			if err := recordSubscribed(ctx, uc.deps, s, false); err != nil {
				return err
			}
			send = &s
		} else if existing.Resubscribe(token, now) {
			existing.SalesChannelID = in.SalesChannelID
			if err := uc.deps.Repo.Update(ctx, existing); err != nil {
				return err
			}
			if err := recordSubscribed(ctx, uc.deps, *existing, true); err != nil {
				return err
			}
			send = existing
		}
		if send != nil {
			store, err = uc.deps.Stores.Store(ctx, in.SalesChannelID)
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	if send == nil {
		return nil
	}
	// Kept without its working links, like a sign-in email.
	msg, err := appmc.SelfSentEmail(ctx, uc.deps.Emails, mcDomain.DefaultNewsletterConfirmation, store.Locale, email, map[string]any{
		"store_name":       store.Name,
		"confirm_link":     uc.deps.ConfirmURL(in.SalesChannelID, token),
		"unsubscribe_link": uc.deps.UnsubscribeURL(in.SalesChannelID, send.UnsubscribeToken),
		"days":             int(newsletter.ConfirmationTTL / (24 * time.Hour)),
	}, "confirm_link", "unsubscribe_link")
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	if err := uc.deps.Mailer.Send(ctx, msg); err != nil {
		return fmt.Errorf("subscribe: send confirmation: %w", err)
	}
	return nil
}

func recordSubscribed(ctx context.Context, deps Deps, s newsletter.Subscriber, resubscribed bool) error {
	return eventrecord.Record(ctx, deps.Outbox, events.NewsletterSubscriberSubscribed, s.ID, eventrecord.Data{
		"sales_channel_id": s.SalesChannelID, "resubscribed": resubscribed,
	})
}
