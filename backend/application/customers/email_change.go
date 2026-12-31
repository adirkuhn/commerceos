package customers

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// emailCustomers is the customer repository narrowed to point of use.
type emailCustomers interface {
	FindByID(ctx context.Context, id string) (*customersDomain.Customer, error)
	Update(ctx context.Context, c *customersDomain.Customer) error
}

// staffNotifier tells the shop's staff something (in-app, maybe by email).
type staffNotifier interface {
	Execute(ctx context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error)
}

// EmailChangeDeps is what the email change use cases share (#344).
type EmailChangeDeps struct {
	DB        *gorm.DB
	Customers emailCustomers
	Requests  customersDomain.EmailChangeRepository
	History   customersDomain.ContactChangeRepository
	// Mail sends through the shop's own email connection.
	Mail     messaging.Client
	Notifier staffNotifier
	// Emails writes the emails from the shop's Message Center templates
	// (#409).
	Emails appmc.Composer
	Outbox eventrecord.Enqueuer
	// LinkBase is the app's public URL; the link is LinkBase/e/<token>.
	LinkBase string
	// Languages are what the emails' language is chosen from (#386): the
	// customer's latest order's, their own, the shop's. Nil: their own.
	Languages replyLanguageSource
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

func (d EmailChangeDeps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// send is the email of template key to to, about customerID, in
// language; the history keeps it without the values named in notKept.
func (d EmailChangeDeps) send(ctx context.Context, to, customerID, key, language string, values map[string]any, notKept ...string) error {
	msg, err := appmc.SelfSentEmail(ctx, d.Emails, key, locale.Of(language), to, values, notKept...)
	if err != nil {
		return err
	}
	msg.Kept.CustomerID = customerID
	return d.Mail.Send(ctx, msg)
}

// EmailChangeLink is the confirmation page for token.
func EmailChangeLink(base, token string) string { return strings.TrimRight(base, "/") + "/e/" + token }

// owned is the request changeID of customerID.
func (d EmailChangeDeps) owned(ctx context.Context, customerID, changeID string) (*customersDomain.EmailChange, error) {
	e, err := d.Requests.FindByID(ctx, changeID)
	if err != nil {
		return nil, err
	}
	if e.CustomerID != customerID {
		return nil, customersDomain.ErrEmailChangeNotFound
	}
	return e, nil
}

func record(ctx context.Context, outbox eventrecord.Enqueuer, a events.ActionType, e *customersDomain.EmailChange) error {
	return eventrecord.Record(ctx, outbox, a, e.ID, eventrecord.Data{"customer_id": e.CustomerID})
}

// RequestEmailChangeUseCase asks for a customer's email to change: a
// confirmation link goes to the new address; the old address stays in use
// until staff approve. An open request of the customer is replaced.
type RequestEmailChangeUseCase struct{ d EmailChangeDeps }

func NewRequestEmailChangeUseCase(d EmailChangeDeps) *RequestEmailChangeUseCase {
	return &RequestEmailChangeUseCase{d: d}
}

func (uc *RequestEmailChangeUseCase) Execute(ctx context.Context, customerID, email, requestedBy string) (*customersDomain.EmailChange, error) {
	var out customersDomain.EmailChange
	var token, language, firstName string
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		c, err := uc.d.Customers.FindByID(ctx, customerID)
		if err != nil {
			return err
		}
		firstName = c.FirstName
		now := uc.d.now()
		e, tok, err := customersDomain.NewEmailChange(*c, email, requestedBy, now)
		if err != nil {
			return err
		}
		earlier, err := uc.d.Requests.ListByCustomer(ctx, c.ID)
		if err != nil {
			return err
		}
		for i := range earlier {
			if !earlier[i].Open() {
				continue
			}
			earlier[i].Cancel(now)
			if err := uc.d.Requests.Save(ctx, &earlier[i]); err != nil {
				return err
			}
			if err := record(ctx, uc.d.Outbox, events.EmailChangeCancelled, &earlier[i]); err != nil {
				return err
			}
		}
		if err := uc.d.Requests.Create(ctx, &e); err != nil {
			return err
		}
		out, token = e, tok
		if language, err = replyLanguageOf(ctx, uc.d.Languages, c, nil); err != nil {
			return err
		}
		return record(ctx, uc.d.Outbox, events.EmailChangeRequested, &e)
	})
	if err != nil {
		return nil, fmt.Errorf("requestEmailChange: %w", err)
	}
	// Kept without its working link: only the new address may confirm.
	if err := uc.d.send(ctx, out.NewEmail, out.CustomerID, mcDomain.DefaultEmailChangeConfirm, language, map[string]any{
		"customer_first_name": firstName, "new_email": out.NewEmail, "link": EmailChangeLink(uc.d.LinkBase, token),
		"hours": int(customersDomain.EmailChangeTTL / time.Hour),
	}, "link"); err != nil {
		return nil, fmt.Errorf("requestEmailChange: send link: %w", err)
	}
	return &out, nil
}

// ConfirmEmailChangeUseCase is the customer opening the link (no sign-in):
// the new address is theirs, and staff are asked to approve the change.
type ConfirmEmailChangeUseCase struct{ d EmailChangeDeps }

func NewConfirmEmailChangeUseCase(d EmailChangeDeps) *ConfirmEmailChangeUseCase {
	return &ConfirmEmailChangeUseCase{d: d}
}

// Execute confirms the request of token, whatever the shop: the token
// names it.
func (uc *ConfirmEmailChangeUseCase) Execute(ctx context.Context, token string) error {
	var found *customersDomain.EmailChange
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), uc.d.DB, func(ctx context.Context) error {
		var err error
		found, err = uc.d.Requests.FindByTokenHash(ctx, customersDomain.HashEmailChangeToken(token))
		return err
	})
	if err != nil {
		return fmt.Errorf("confirmEmailChange: %w", err)
	}
	shop := tenant.AsTenant(ctx, found.TenantID)
	var name string
	var e *customersDomain.EmailChange
	err = tenant.WithTenant(shop, uc.d.DB, func(ctx context.Context) error {
		var err error
		if e, err = uc.d.Requests.FindByID(ctx, found.ID); err != nil {
			return err
		}
		if err := e.Confirm(uc.d.now()); err != nil {
			return err
		}
		c, err := uc.d.Customers.FindByID(ctx, e.CustomerID)
		if err != nil {
			return err
		}
		name = strings.TrimSpace(c.FirstName + " " + c.LastName)
		if err := uc.d.Requests.Save(ctx, e); err != nil {
			return err
		}
		return record(ctx, uc.d.Outbox, events.EmailChangeConfirmed, e)
	})
	if err != nil {
		return fmt.Errorf("confirmEmailChange: %w", err)
	}
	if _, err := uc.d.Notifier.Execute(shop, appnotifications.CreateNotificationInput{Type: notificationsDomain.TypeEmailChangeConfirmed,
		Params: map[string]any{"name": name, "old": e.OldEmail, "new": e.NewEmail},
		Link:   "/email-changes/" + e.ID}); err != nil {
		return fmt.Errorf("confirmEmailChange: notify: %w", err)
	}
	return nil
}

// DecideEmailChangeUseCase is staff approving or refusing a confirmed
// change. Approved, the customer's email is the new address (their open
// orders keep the address they were placed with), it is in their history,
// and the old address is told.
type DecideEmailChangeUseCase struct{ d EmailChangeDeps }

func NewDecideEmailChangeUseCase(d EmailChangeDeps) *DecideEmailChangeUseCase {
	return &DecideEmailChangeUseCase{d: d}
}

func (uc *DecideEmailChangeUseCase) Approve(ctx context.Context, customerID, changeID, actor string) (*customersDomain.EmailChange, error) {
	var out customersDomain.EmailChange
	var language, firstName string
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		e, err := uc.d.owned(ctx, customerID, changeID)
		if err != nil {
			return err
		}
		now := uc.d.now()
		if err := e.Approve(actor, now); err != nil {
			return err
		}
		c, err := uc.d.Customers.FindByID(ctx, customerID)
		if err != nil {
			return err
		}
		before := c.Email
		firstName = c.FirstName
		c.Email, c.DateModified = e.NewEmail, now
		if err := uc.d.Customers.Update(ctx, c); err != nil {
			return err
		}
		if err := uc.d.Requests.Save(ctx, e); err != nil {
			return err
		}
		if err := uc.d.History.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: customersDomain.ContactFieldEmail,
			OldValue: before, NewValue: e.NewEmail, Actor: actor, CreatedAt: now}); err != nil {
			return err
		}
		out = *e
		if language, err = replyLanguageOf(ctx, uc.d.Languages, c, nil); err != nil {
			return err
		}
		out.OldEmail = before
		return record(ctx, uc.d.Outbox, events.EmailChangeApproved, e)
	})
	if err != nil {
		return nil, fmt.Errorf("approveEmailChange: %w", err)
	}
	if out.OldEmail != "" {
		// The change is made: a notice that fails is logged, not undone.
		if err := uc.d.send(ctx, out.OldEmail, out.CustomerID, mcDomain.DefaultEmailChangedNotice, language, map[string]any{
			"customer_first_name": firstName, "new_email": out.NewEmail,
		}); err != nil {
			log.Printf("approveEmailChange %s: tell old address: %v", out.ID, err)
		}
	}
	return &out, nil
}

func (uc *DecideEmailChangeUseCase) Refuse(ctx context.Context, customerID, changeID, reason, actor string) (*customersDomain.EmailChange, error) {
	var out customersDomain.EmailChange
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		e, err := uc.d.owned(ctx, customerID, changeID)
		if err != nil {
			return err
		}
		if err := e.Refuse(actor, reason, uc.d.now()); err != nil {
			return err
		}
		if err := uc.d.Requests.Save(ctx, e); err != nil {
			return err
		}
		out = *e
		return record(ctx, uc.d.Outbox, events.EmailChangeRefused, e)
	})
	if err != nil {
		return nil, fmt.Errorf("refuseEmailChange: %w", err)
	}
	return &out, nil
}

// EmailChangesQuery reads a customer's email change requests.
type EmailChangesQuery struct{ d EmailChangeDeps }

func NewEmailChangesQuery(d EmailChangeDeps) *EmailChangesQuery { return &EmailChangesQuery{d: d} }

func (q *EmailChangesQuery) List(ctx context.Context, customerID string) ([]customersDomain.EmailChange, error) {
	var out []customersDomain.EmailChange
	err := tenant.WithTenant(ctx, q.d.DB, func(ctx context.Context) error {
		if _, err := q.d.Customers.FindByID(ctx, customerID); err != nil {
			return err
		}
		var err error
		out, err = q.d.Requests.ListByCustomer(ctx, customerID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listEmailChanges: %w", err)
	}
	return out, nil
}

// ByID is the request changeID, whoever's it is.
func (q *EmailChangesQuery) ByID(ctx context.Context, changeID string) (*customersDomain.EmailChange, error) {
	var out *customersDomain.EmailChange
	err := tenant.WithTenant(ctx, q.d.DB, func(ctx context.Context) error {
		var err error
		out, err = q.d.Requests.FindByID(ctx, changeID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getEmailChange: %w", err)
	}
	return out, nil
}

func (q *EmailChangesQuery) Get(ctx context.Context, customerID, changeID string) (*customersDomain.EmailChange, error) {
	var out *customersDomain.EmailChange
	err := tenant.WithTenant(ctx, q.d.DB, func(ctx context.Context) error {
		var err error
		out, err = q.d.owned(ctx, customerID, changeID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getEmailChange: %w", err)
	}
	return out, nil
}
