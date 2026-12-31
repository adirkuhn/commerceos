package customers_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/application/messagecenter/messagecentertest"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/messaging"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
)

// emailWorld is the customers, requests, mail and staff the email change
// use cases see.
type emailWorld struct {
	customers map[string]*customersDomain.Customer
	requests  map[string]*customersDomain.EmailChange
	order     []string
	history   *memContactChanges
	outbox    *eventrecordtest.Outbox
	mails     []messaging.Message
	mailErr   error
	notified  []appnotifications.CreateNotificationInput
	now       time.Time
}

func newEmailWorld() *emailWorld {
	return &emailWorld{customers: map[string]*customersDomain.Customer{"c-1": {ID: "c-1", FirstName: "Ana", LastName: "Lima", Email: "ana@old.example",
		Invoicing: customersDomain.Invoicing{Language: "pt-BR"}}},
		requests: map[string]*customersDomain.EmailChange{}, history: &memContactChanges{}, outbox: &eventrecordtest.Outbox{},
		now: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)}
}

func (w *emailWorld) FindByID(_ context.Context, id string) (*customersDomain.Customer, error) {
	c, ok := w.customers[id]
	if !ok {
		return nil, customersDomain.ErrCustomerNotFound
	}
	cp := *c
	return &cp, nil
}

func (w *emailWorld) Update(_ context.Context, c *customersDomain.Customer) error {
	cp := *c
	w.customers[c.ID] = &cp
	return nil
}

func (w *emailWorld) Send(_ context.Context, m messaging.Message) error {
	if w.mailErr != nil {
		return w.mailErr
	}
	w.mails = append(w.mails, m)
	return nil
}

func (w *emailWorld) Execute(_ context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	w.notified = append(w.notified, in)
	return &notificationsDomain.Notification{}, nil
}

type emailRequests struct{ w *emailWorld }

func (r emailRequests) Create(_ context.Context, e *customersDomain.EmailChange) error {
	e.ID, e.TenantID = fmt.Sprintf("ec-%d", len(r.w.requests)+1), "t-1"
	cp := *e
	r.w.requests[e.ID] = &cp
	r.w.order = append([]string{e.ID}, r.w.order...)
	return nil
}

func (r emailRequests) FindByID(_ context.Context, id string) (*customersDomain.EmailChange, error) {
	e, ok := r.w.requests[id]
	if !ok {
		return nil, customersDomain.ErrEmailChangeNotFound
	}
	cp := *e
	return &cp, nil
}

func (r emailRequests) FindByTokenHash(_ context.Context, hash []byte) (*customersDomain.EmailChange, error) {
	for _, e := range r.w.requests {
		if string(e.TokenHash) == string(hash) {
			cp := *e
			return &cp, nil
		}
	}
	return nil, customersDomain.ErrEmailChangeNotFound
}

func (r emailRequests) ListByCustomer(_ context.Context, customerID string) ([]customersDomain.EmailChange, error) {
	var out []customersDomain.EmailChange
	for _, id := range r.w.order {
		if e := r.w.requests[id]; e.CustomerID == customerID {
			out = append(out, *e)
		}
	}
	return out, nil
}

func (r emailRequests) ListOpen(context.Context) ([]customersDomain.EmailChange, error) {
	return nil, nil
}

func (r emailRequests) Save(_ context.Context, e *customersDomain.EmailChange) error {
	cp := *e
	r.w.requests[e.ID] = &cp
	return nil
}

func (w *emailWorld) deps(t *testing.T, txs int) appcustomers.EmailChangeDeps {
	return appcustomers.EmailChangeDeps{Emails: &messagecentertest.BuiltIn{}, DB: newMockGormDBTxs(t, txs), Customers: w, Requests: emailRequests{w}, History: w.history,
		Mail: w, Notifier: w, Outbox: w.outbox, LinkBase: "https://app.example/", Now: func() time.Time { return w.now }}
}

// tokenOf is the token in the link of the last email.
func (w *emailWorld) tokenOf(t *testing.T) string {
	t.Helper()
	require.NotEmpty(t, w.mails)
	body := w.mails[len(w.mails)-1].Body
	i := strings.Index(body, "https://app.example/e/")
	require.GreaterOrEqual(t, i, 0, body)
	return strings.Fields(body[i+len("https://app.example/e/"):])[0]
}

// #344: request → the customer confirms by the link → staff approve; the
// old address stays until then and is told after.
func TestEmailChange_requestConfirmApprove(t *testing.T) {
	ctx := context.Background()
	w := newEmailWorld()
	e, err := appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "Ana@New.example", "user-1")
	require.NoError(t, err)
	require.Len(t, w.mails, 1)
	assert.Equal(t, "ana@new.example", w.mails[0].To, "the link goes to the new address")
	assert.Equal(t, "Confirme seu novo e-mail", w.mails[0].Subject, "in the customer's language")
	assert.Equal(t, "c-1", w.mails[0].Kept.CustomerID)
	assert.Equal(t, "ana@old.example", w.customers["c-1"].Email, "the old address stays")

	_, err = appcustomers.NewDecideEmailChangeUseCase(w.deps(t, 1)).Approve(ctx, "c-1", e.ID, "user-2")
	assert.ErrorIs(t, err, customersDomain.ErrEmailChangeNotConfirmed, "not before the customer confirmed")

	require.NoError(t, appcustomers.NewConfirmEmailChangeUseCase(w.deps(t, 2)).Execute(ctx, w.tokenOf(t)))
	assert.Equal(t, customersDomain.EmailChangeConfirmed, w.requests[e.ID].Status)
	require.Len(t, w.notified, 1, "staff are asked")
	assert.Equal(t, notificationsDomain.TypeEmailChangeConfirmed, w.notified[0].Type)
	assert.Equal(t, map[string]any{"name": "Ana Lima", "old": "ana@old.example", "new": "ana@new.example"}, w.notified[0].Params)
	assert.Equal(t, "/email-changes/"+e.ID, w.notified[0].Link, "the request's own page")
	assert.Equal(t, "ana@old.example", w.customers["c-1"].Email)

	got, err := appcustomers.NewDecideEmailChangeUseCase(w.deps(t, 1)).Approve(ctx, "c-1", e.ID, "user-2")
	require.NoError(t, err)
	assert.Equal(t, customersDomain.EmailChangeApproved, got.Status)
	assert.Equal(t, "ana@new.example", w.customers["c-1"].Email)
	require.Len(t, w.history.added, 1)
	assert.Equal(t, customersDomain.ContactChange{CustomerID: "c-1", Field: "email", OldValue: "ana@old.example", NewValue: "ana@new.example",
		Actor: "user-2", CreatedAt: w.now}, w.history.added[0])
	last := w.mails[len(w.mails)-1]
	assert.Equal(t, "ana@old.example", last.To, "the old address is told")
	assert.Contains(t, last.Body, "ana@new.example")
	assert.Equal(t, []string{"customers.email_change.requested", "customers.email_change.confirmed", "customers.email_change.approved"}, w.outbox.Subjects())
}

func TestEmailChange_refused(t *testing.T) {
	ctx := context.Background()
	w := newEmailWorld()
	e, err := appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "ana@new.example", "user-1")
	require.NoError(t, err)
	got, err := appcustomers.NewDecideEmailChangeUseCase(w.deps(t, 1)).Refuse(ctx, "c-1", e.ID, "not her", "user-2")
	require.NoError(t, err)
	assert.Equal(t, customersDomain.EmailChangeRefused, got.Status)
	assert.Equal(t, "ana@old.example", w.customers["c-1"].Email)
	assert.Empty(t, w.history.added)
	err = appcustomers.NewConfirmEmailChangeUseCase(w.deps(t, 2)).Execute(ctx, w.tokenOf(t))
	assert.ErrorIs(t, err, customersDomain.ErrEmailChangeNotPending, "a refused link no longer confirms")
	assert.Empty(t, w.notified)
}

func TestEmailChange_aNewRequestReplacesTheOpenOne(t *testing.T) {
	ctx := context.Background()
	w := newEmailWorld()
	first, err := appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "ana@one.example", "user-1")
	require.NoError(t, err)
	oldToken := w.tokenOf(t)
	_, err = appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "ana@two.example", "user-1")
	require.NoError(t, err)
	assert.Equal(t, customersDomain.EmailChangeCancelled, w.requests[first.ID].Status)
	assert.ErrorIs(t, appcustomers.NewConfirmEmailChangeUseCase(w.deps(t, 2)).Execute(ctx, oldToken), customersDomain.ErrEmailChangeNotPending)
	assert.Contains(t, w.outbox.Subjects(), "customers.email_change.cancelled")
}

func TestEmailChange_refusals(t *testing.T) {
	ctx := context.Background()
	w := newEmailWorld()
	_, err := appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "", "u")
	assert.ErrorIs(t, err, customersDomain.ErrInvalidEmail, "an email cannot be removed")
	_, err = appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "ANA@old.example", "u")
	assert.ErrorIs(t, err, customersDomain.ErrEmailUnchanged)
	_, err = appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "nope", "x@y.example", "u")
	assert.ErrorIs(t, err, customersDomain.ErrCustomerNotFound)
	assert.ErrorIs(t, appcustomers.NewConfirmEmailChangeUseCase(w.deps(t, 2)).Execute(ctx, "unknown"), customersDomain.ErrEmailChangeNotFound)

	w.mailErr = errors.New("smtp down")
	_, err = appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "ana@new.example", "u")
	assert.ErrorIs(t, err, w.mailErr, "staff see the link was not sent")
	w.mailErr = nil

	e, err := appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "ana@new.example", "u")
	require.NoError(t, err)
	w.now = w.now.Add(customersDomain.EmailChangeTTL)
	assert.ErrorIs(t, appcustomers.NewConfirmEmailChangeUseCase(w.deps(t, 2)).Execute(ctx, w.tokenOf(t)), customersDomain.ErrEmailChangeExpired)

	w.customers["c-2"] = &customersDomain.Customer{ID: "c-2"}
	_, err = appcustomers.NewDecideEmailChangeUseCase(w.deps(t, 1)).Refuse(ctx, "c-2", e.ID, "", "u")
	assert.ErrorIs(t, err, customersDomain.ErrEmailChangeNotFound, "another customer's request")
	_, err = appcustomers.NewEmailChangesQuery(w.deps(t, 1)).Get(ctx, "c-2", e.ID)
	assert.ErrorIs(t, err, customersDomain.ErrEmailChangeNotFound)
	byID, err := appcustomers.NewEmailChangesQuery(w.deps(t, 1)).ByID(ctx, e.ID)
	require.NoError(t, err)
	assert.Equal(t, "c-1", byID.CustomerID)
	list, err := appcustomers.NewEmailChangesQuery(w.deps(t, 1)).List(ctx, "c-1")
	require.NoError(t, err)
	assert.Len(t, list, 2)
}
