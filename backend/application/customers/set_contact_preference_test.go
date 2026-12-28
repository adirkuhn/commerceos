package customers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

type memContactChanges struct {
	added []customersDomain.ContactChange
	err   error
}

func (m *memContactChanges) Add(_ context.Context, c *customersDomain.ContactChange) error {
	if m.err != nil {
		return m.err
	}
	m.added = append(m.added, *c)
	return nil
}

func (m *memContactChanges) ListByCustomer(_ context.Context, id string) ([]customersDomain.ContactChange, error) {
	var out []customersDomain.ContactChange
	for i := len(m.added) - 1; i >= 0; i-- {
		if m.added[i].CustomerID == id {
			out = append(out, m.added[i])
		}
	}
	return out, m.err
}

// #344: staff set how a customer is told about shipments; the change is
// in the customer's history (who, old, new) and raises its event.
func TestSetContactPreference(t *testing.T) {
	repo := &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c-1", FirstName: "Ana"}}
	changes, outbox := &memContactChanges{}, &eventrecordtest.Outbox{}
	uc := appcustomers.NewSetContactPreferenceUseCase(newMockGormDB(t), repo, changes, outbox)

	c, err := uc.Execute(context.Background(), "c-1", "whatsapp", "user-1")
	require.NoError(t, err)
	assert.Equal(t, customersDomain.TrackingWhatsApp, c.TrackingChannel)
	require.Len(t, repo.updated, 1)
	require.Len(t, changes.added, 1)
	assert.Equal(t, customersDomain.ContactChange{CustomerID: "c-1", Field: "tracking_channel", OldValue: "", NewValue: "whatsapp", Actor: "user-1",
		CreatedAt: changes.added[0].CreatedAt}, changes.added[0])
	assert.Equal(t, []string{"customers.customer.contact_preference_changed"}, outbox.Subjects())
}

func TestSetContactPreference_theSameChoiceRecordsNothing(t *testing.T) {
	repo := &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c-1", TrackingChannel: customersDomain.TrackingBoth}}
	changes, outbox := &memContactChanges{}, &eventrecordtest.Outbox{}
	uc := appcustomers.NewSetContactPreferenceUseCase(newMockGormDB(t), repo, changes, outbox)

	_, err := uc.Execute(context.Background(), "c-1", "both", "user-1")
	require.NoError(t, err)
	assert.Empty(t, repo.updated)
	assert.Empty(t, changes.added)
	assert.Empty(t, outbox.Events)
}

func TestSetContactPreference_errors(t *testing.T) {
	uc := appcustomers.NewSetContactPreferenceUseCase(newMockGormDB(t), &stubCustomerRepo{}, &memContactChanges{}, &eventrecordtest.Outbox{})
	_, err := uc.Execute(context.Background(), "c-1", "sms", "u")
	assert.ErrorIs(t, err, customersDomain.ErrInvalidTrackingChannel)

	uc = appcustomers.NewSetContactPreferenceUseCase(newMockGormDB(t), &stubCustomerRepo{findErr: customersDomain.ErrCustomerNotFound}, &memContactChanges{}, &eventrecordtest.Outbox{})
	_, err = uc.Execute(context.Background(), "nope", "email", "u")
	assert.ErrorIs(t, err, customersDomain.ErrCustomerNotFound)

	boom := errors.New("boom")
	uc = appcustomers.NewSetContactPreferenceUseCase(newMockGormDB(t), &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c-1"}}, &memContactChanges{err: boom}, &eventrecordtest.Outbox{})
	_, err = uc.Execute(context.Background(), "c-1", "email", "u")
	assert.ErrorIs(t, err, boom)

	uc = appcustomers.NewSetContactPreferenceUseCase(newMockGormDB(t), &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c-1"}, updateErr: boom}, &memContactChanges{}, &eventrecordtest.Outbox{})
	_, err = uc.Execute(context.Background(), "c-1", "email", "u")
	assert.ErrorIs(t, err, boom)
}

func TestListContactChanges(t *testing.T) {
	changes := &memContactChanges{added: []customersDomain.ContactChange{
		{CustomerID: "c-1", NewValue: "both"}, {CustomerID: "c-2", NewValue: "email"}, {CustomerID: "c-1", NewValue: "whatsapp"}}}
	uc := appcustomers.NewListContactChangesUseCase(newMockGormDB(t), &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c-1"}}, changes)
	got, err := uc.Execute(context.Background(), "c-1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "whatsapp", got[0].NewValue)

	uc = appcustomers.NewListContactChangesUseCase(newMockGormDB(t), &stubCustomerRepo{findErr: customersDomain.ErrCustomerNotFound}, changes)
	_, err = uc.Execute(context.Background(), "nope")
	assert.ErrorIs(t, err, customersDomain.ErrCustomerNotFound)
}
