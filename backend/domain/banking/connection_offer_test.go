package banking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
)

func TestOffer_KeepsWhatIsNotLinkedYet(t *testing.T) {
	c := authorised(t)

	offered := c.Offer([]bankfeed.Account{
		{ExternalID: "ext-1", Name: "Linked already", Currency: "EUR"},
		{ExternalID: "ext-2", Name: "Savings", IBAN: "NL91ABNA0417164300", Currency: "eur"},
		{ExternalID: "", Name: "No id"},
	})

	require.Len(t, offered, 1)
	assert.Equal(t, banking.OfferedAccount{ExternalID: "ext-2", Name: "Savings", IBAN: "NL91ABNA0417164300", Currency: "EUR"}, offered[0])
	assert.Equal(t, banking.ConnectionChooseAccounts, c.Status(now), "the shop picks before anything more is read")
}

func TestOffer_NothingNewLeavesTheConnectionAsItWas(t *testing.T) {
	c := authorised(t)
	assert.Empty(t, c.Offer([]bankfeed.Account{{ExternalID: "ext-1", Currency: "EUR"}}))
	assert.Equal(t, banking.ConnectionLinked, c.Status(now))
}

func TestChoose_TakesTheTickedOnesAndForgetsTheRest(t *testing.T) {
	c := consent(t)
	c.Authorised("session-1", now.AddDate(0, 0, 90), now)
	c.Offer([]bankfeed.Account{{ExternalID: "a", Currency: "EUR"}, {ExternalID: "b", Currency: "EUR"}, {ExternalID: "c", Currency: "USD"}})
	assert.Equal(t, banking.ConnectionChooseAccounts, c.Status(now))
	assert.False(t, c.Due(now))

	_, err := c.Choose([]string{"a", "x"})
	assert.ErrorIs(t, err, banking.ErrConnectionNotOffered)

	chosen, err := c.Choose([]string{"c", "a", "a"})
	require.NoError(t, err)
	require.Len(t, chosen, 2)
	assert.Equal(t, "a", chosen[0].ExternalID)
	assert.Equal(t, "c", chosen[1].ExternalID)
	assert.Empty(t, c.Offers)
	assert.Equal(t, banking.ConnectionNoAccounts, c.Status(now), "linked once the accounts are in")

	none, err := c.Choose(nil)
	require.NoError(t, err)
	assert.Empty(t, none, "choosing none is allowed")
}

func TestAbandoned(t *testing.T) {
	const days = 30
	after := time.Duration(days) * 24 * time.Hour

	pending := consent(t)
	assert.False(t, pending.Abandoned(now.AddDate(0, 0, days-1), after), "still being given at the bank")
	assert.True(t, pending.Abandoned(now.AddDate(0, 0, days), after), "never finished")

	ended := authorised(t) // valid for 90 days
	assert.False(t, ended.Abandoned(now.AddDate(0, 0, 90), after), "just expired")
	assert.False(t, ended.Abandoned(now.AddDate(0, 0, 90+days-1), after))
	assert.True(t, ended.Abandoned(now.AddDate(0, 0, 90+days), after), "expired long enough ago")

	renewing := authorised(t)
	require.NoError(t, renewing.Reauthorise("NL", "Example Bank", "new-state", now))
	assert.False(t, renewing.Abandoned(now.AddDate(0, 0, days), after), "a working consent being renewed stays")

	key, err := banking.NewKeyConnection("t1", "sealed", now)
	require.NoError(t, err)
	assert.False(t, key.Abandoned(now.AddDate(1, 0, 0), after), "a key without an end date stays")
}

func TestConnectionSettings_CleanupDays(t *testing.T) {
	s := banking.DefaultConnectionSettings("t1")
	assert.Equal(t, 30, s.CleanupAfterDays)
	assert.Equal(t, 30*24*time.Hour, s.CleanupAfter())

	require.NoError(t, s.Update(true, "", 7, now))
	assert.Equal(t, 7, s.CleanupAfterDays)
	assert.ErrorIs(t, s.Update(true, "", 0, now), banking.ErrConnectionCleanupDays)
	assert.ErrorIs(t, s.Update(true, "", 366, now), banking.ErrConnectionCleanupDays)
}
