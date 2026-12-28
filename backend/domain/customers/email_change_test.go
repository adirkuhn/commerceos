package customers_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/customers"
)

var e0 = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// #344: a new email address is a request: the customer confirms it by a
// link, staff approve or refuse it; the old address stays until then.
func TestEmailChange_confirmThenApprove(t *testing.T) {
	c := customers.Customer{ID: "c-1", Email: "ana@old.example"}
	e, token, err := customers.NewEmailChange(c, "  Ana@New.Example ", "user-1", e0)
	require.NoError(t, err)
	assert.Equal(t, "ana@new.example", e.NewEmail)
	assert.Equal(t, "ana@old.example", e.OldEmail)
	assert.Equal(t, customers.EmailChangePending, e.Status)
	assert.Equal(t, e0.Add(customers.EmailChangeTTL), e.ExpiresAt)
	assert.GreaterOrEqual(t, len(token), 40)
	assert.Equal(t, customers.HashEmailChangeToken(token), e.TokenHash)
	assert.True(t, e.Open())

	assert.ErrorIs(t, e.Approve("user-2", e0), customers.ErrEmailChangeNotConfirmed, "not before the customer confirmed")
	require.NoError(t, e.Confirm(e0.Add(time.Hour)))
	assert.Equal(t, customers.EmailChangeConfirmed, e.Status)
	assert.ErrorIs(t, e.Confirm(e0.Add(time.Hour)), customers.ErrEmailChangeNotPending)

	require.NoError(t, e.Approve("user-2", e0.Add(2*time.Hour)))
	assert.Equal(t, customers.EmailChangeApproved, e.Status)
	assert.Equal(t, "user-2", e.DecidedBy)
	assert.False(t, e.Open())
}

func TestEmailChange_refuseExpireCancel(t *testing.T) {
	c := customers.Customer{ID: "c-1", Email: "ana@old.example"}
	e, _, err := customers.NewEmailChange(c, "ana@new.example", "user-1", e0)
	require.NoError(t, err)
	assert.ErrorIs(t, e.Confirm(e0.Add(customers.EmailChangeTTL)), customers.ErrEmailChangeExpired)

	require.NoError(t, e.Refuse("user-2", "not the customer", e0))
	assert.Equal(t, customers.EmailChangeRefused, e.Status)
	assert.Equal(t, "not the customer", e.Reason)
	assert.ErrorIs(t, e.Refuse("user-2", "", e0), customers.ErrEmailChangeClosed)

	e, _, err = customers.NewEmailChange(c, "ana@new.example", "user-1", e0)
	require.NoError(t, err)
	require.NoError(t, e.Confirm(e0))
	e.Cancel(e0)
	assert.Equal(t, customers.EmailChangeCancelled, e.Status)
}

func TestEmailChange_refusals(t *testing.T) {
	c := customers.Customer{ID: "c-1", Email: "ana@old.example"}
	for _, bad := range []string{"", "  ", "not-an-email", "Ana <ana@new.example>"} {
		_, _, err := customers.NewEmailChange(c, bad, "u", e0)
		assert.ErrorIs(t, err, customers.ErrInvalidEmail, bad)
	}
	_, _, err := customers.NewEmailChange(c, "ANA@old.example", "u", e0)
	assert.ErrorIs(t, err, customers.ErrEmailUnchanged)
}

// Carriers need an email: once a customer has one it cannot be emptied.
func TestEmailCannotBeRemoved(t *testing.T) {
	assert.ErrorIs(t, customers.EmailRemovable("ana@old.example", ""), customers.ErrEmailRequired)
	assert.NoError(t, customers.EmailRemovable("ana@old.example", "ana@new.example"))
	assert.NoError(t, customers.EmailRemovable("", ""), "a customer who never had one")
}

func TestEmailChangeMails(t *testing.T) {
	s, b := customers.EmailChangeMail("https://app.example/e/tok", "nl")
	assert.Equal(t, "Bevestig je nieuwe e-mailadres", s)
	assert.Contains(t, b, "https://app.example/e/tok")
	s, b = customers.EmailChangedNotice("ana@new.example", "pt-BR")
	assert.Equal(t, "Seu e-mail foi alterado", s)
	assert.Contains(t, b, "ana@new.example")
}
