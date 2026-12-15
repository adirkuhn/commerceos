package banking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
)

func consent(t *testing.T) *banking.Connection {
	t.Helper()
	c, err := banking.NewConsentConnection("t1", "nl", "Example Bank", "state-hash", now)
	require.NoError(t, err)
	return c
}

func authorised(t *testing.T) *banking.Connection {
	t.Helper()
	c := consent(t)
	c.Authorised("session-1", now.AddDate(0, 0, 90), now)
	c.Accounts = []banking.LinkedAccount{{AccountID: "acc-1", ExternalID: "ext-1"}}
	return c
}

func TestNewConsentConnection_WaitsForTheBank(t *testing.T) {
	c := consent(t)

	assert.Equal(t, banking.FeedEnableBanking, c.Provider)
	assert.Equal(t, "NL", c.Country)
	assert.Equal(t, banking.ConnectionPending, c.Status(now))
	assert.False(t, c.Due(now))
}

func TestNewConsentConnection_Refused(t *testing.T) {
	_, err := banking.NewConsentConnection("t1", "Netherlands", "Example Bank", "h", now)
	assert.ErrorIs(t, err, banking.ErrConnectionCountry)

	_, err = banking.NewConsentConnection("t1", "NL", " ", "h", now)
	assert.ErrorIs(t, err, banking.ErrConnectionBankRequired)
}

func TestAuthorised_LinksAndForgetsTheState(t *testing.T) {
	c := consent(t)
	c.ExpiryWarnedAt = &now

	c.Authorised("session-1", now.AddDate(0, 0, 90), now)

	assert.Equal(t, "session-1", c.SessionID)
	assert.Empty(t, c.StateHash)
	assert.Nil(t, c.ExpiryWarnedAt, "a new consent is warned about again")
	assert.Equal(t, banking.ConnectionNoAccounts, c.Status(now))
}

func TestNewKeyConnection(t *testing.T) {
	c, err := banking.NewKeyConnection("t1", "sealed", now)
	require.NoError(t, err)
	assert.Equal(t, banking.FeedRevolut, c.Provider)
	assert.Equal(t, "Revolut Business", c.BankName)

	_, err = banking.NewKeyConnection("t1", "", now)
	assert.ErrorIs(t, err, banking.ErrConnectionKeyRequired)
}

func TestDue_OncePerDay(t *testing.T) {
	c := authorised(t)
	assert.True(t, c.Due(now), "never synced")

	c.Succeeded(now)
	assert.False(t, c.Due(now.Add(time.Hour)))
	assert.True(t, c.Due(now.Add(24*time.Hour)))
	assert.Equal(t, banking.ConnectionLinked, c.Status(now))
}

func TestDue_NotWithoutAccountsOrAfterExpiry(t *testing.T) {
	c := authorised(t)
	c.Accounts = nil
	assert.False(t, c.Due(now))

	c = authorised(t)
	later := now.AddDate(0, 0, 91)
	assert.False(t, c.Due(later))
	assert.Equal(t, banking.ConnectionExpired, c.Status(later))
}

func TestFailed_BacksOffAndTellsOnce(t *testing.T) {
	c := authorised(t)

	assert.True(t, c.Failed(now, "BANK_CONNECTION_FAILED", false))
	assert.Equal(t, now.Add(time.Hour), *c.NextAttemptAt)
	assert.False(t, c.Due(now.Add(30*time.Minute)))
	assert.Equal(t, banking.ConnectionFailing, c.Status(now))

	assert.False(t, c.Failed(now, "BANK_CONNECTION_FAILED", false))
	assert.Equal(t, now.Add(2*time.Hour), *c.NextAttemptAt)
	for i := 0; i < 10; i++ {
		c.Failed(now, "BANK_CONNECTION_FAILED", false)
	}
	assert.Equal(t, now.Add(24*time.Hour), *c.NextAttemptAt, "at most a day")

	c.Succeeded(now)
	assert.Zero(t, c.Failures)
	assert.Empty(t, c.LastErrorCode)
	assert.Nil(t, c.NextAttemptAt)
}

func TestFailed_RateLimitWaitsADay(t *testing.T) {
	c := authorised(t)
	c.Failed(now, "BANK_CONNECTION_RATE_LIMITED", true)
	assert.Equal(t, now.Add(24*time.Hour), *c.NextAttemptAt)
}

func TestFailed_ExpiredStopsSyncing(t *testing.T) {
	c := authorised(t)
	c.Failed(now, banking.ErrConnectionExpired.Code(), false)
	assert.Equal(t, banking.ConnectionExpired, c.Status(now))
	assert.False(t, c.Due(now.AddDate(0, 0, 2)))
}

func TestExpiryWarning_SevenDaysBefore(t *testing.T) {
	c := authorised(t)
	end := *c.ValidUntil

	assert.False(t, c.NeedsExpiryWarning(end.AddDate(0, 0, -8)))
	assert.True(t, c.NeedsExpiryWarning(end.AddDate(0, 0, -7)))
	c.WarnedExpiry(end.AddDate(0, 0, -7))
	assert.False(t, c.NeedsExpiryWarning(end.AddDate(0, 0, -6)), "once")

	k, _ := banking.NewKeyConnection("t1", "sealed", now)
	assert.False(t, k.NeedsExpiryWarning(now), "a key has no end")
}

func TestSyncFrom_OverlapsTheLastSync(t *testing.T) {
	a := banking.LinkedAccount{}
	assert.Equal(t, now.AddDate(0, 0, -90).Truncate(24*time.Hour), banking.SyncFrom(a, now))

	last := now.AddDate(0, 0, -1)
	a.SyncedAt = &last
	assert.Equal(t, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), banking.SyncFrom(a, now))
}

func TestFromFeed_KeyedOnTheProvidersID(t *testing.T) {
	acc := banking.Account{ID: "acc-1", TenantID: "t1", Currency: "EUR"}
	vd := now.AddDate(0, 0, -1)
	feed := []bankfeed.Transaction{
		{ExternalID: "x1", BookingDate: now, ValueDate: &vd, AmountMinor: 1250, Currency: "EUR", CounterpartyName: " Jan  Voorbeeld ", CounterpartyIBAN: "nl91abna0417164300", Description: "RF18 5390 0754 7034"},
		{ExternalID: "x1", BookingDate: now, AmountMinor: 1250, Currency: "EUR"},
		{BookingDate: now, AmountMinor: -500, Currency: "EUR", Description: "fee"},
	}

	ts, err := banking.FromFeed(acc, feed, now)

	require.NoError(t, err)
	require.Len(t, ts, 2, "the same id twice is one transaction")
	assert.Equal(t, banking.SourceAPI, ts[0].Source)
	assert.Equal(t, "Jan Voorbeeld", ts[0].CounterpartyName)
	assert.Equal(t, "NL91ABNA0417164300", ts[0].CounterpartyIBAN)
	assert.Equal(t, "x1", ts[0].BankReference)
	assert.NotEmpty(t, ts[0].DedupeKey)
	assert.NotEqual(t, ts[0].DedupeKey, ts[1].DedupeKey)

	again, _ := banking.FromFeed(acc, feed, now.Add(time.Hour))
	assert.Equal(t, ts[0].DedupeKey, again[0].DedupeKey, "stable across fetches")
	assert.Equal(t, ts[1].DedupeKey, again[1].DedupeKey)
}

func TestFromFeed_RefusesAnotherCurrency(t *testing.T) {
	acc := banking.Account{ID: "acc-1", TenantID: "t1", Currency: "EUR"}
	_, err := banking.FromFeed(acc, []bankfeed.Transaction{{ExternalID: "x", BookingDate: now, AmountMinor: 1, Currency: "USD"}}, now)
	assert.ErrorIs(t, err, banking.ErrCurrencyMismatch)
}

func TestFromFeed_SkipsZeroAmounts(t *testing.T) {
	acc := banking.Account{ID: "acc-1", TenantID: "t1", Currency: "EUR"}
	ts, err := banking.FromFeed(acc, []bankfeed.Transaction{{ExternalID: "x", BookingDate: now, AmountMinor: 0, Currency: "EUR"}}, now)
	require.NoError(t, err)
	assert.Empty(t, ts)
}

func keyConnection(t *testing.T) *banking.Connection {
	t.Helper()
	c, err := banking.NewKeyConnection("t1", "sealed", now)
	require.NoError(t, err)
	c.Accounts = []banking.LinkedAccount{{AccountID: "acc-1", ExternalID: "ext-1"}}
	return c
}

func TestFailed_ARejectedKeyIsTriedAgain(t *testing.T) {
	for _, code := range []string{
		banking.ErrConnectionKeyRejected.Code(), banking.ErrConnectionPermission.Code(), banking.ErrConnectionSignature.Code(),
		banking.ErrConnectionIPNotAllowed.Code(), banking.ErrConnectionClock.Code(),
		// Kept by connections that failed before the reasons were told apart.
		banking.ErrConnectionExpired.Code(),
	} {
		c := keyConnection(t)
		c.Failed(now, code, false)

		assert.Equal(t, banking.ConnectionFailing, c.Status(now), code)
		assert.Equal(t, code, c.LastErrorCode)
		assert.False(t, c.Due(now.Add(30*time.Minute)), code)
		assert.True(t, c.Due(now.Add(time.Hour)), "%s: a key has no end; it is read again", code)
	}
}

func TestNewSigningKeyConnection_WaitsForTheAPIKey(t *testing.T) {
	c, err := banking.NewSigningKeyConnection("t1", "sealed-signing", now)
	require.NoError(t, err)

	assert.Equal(t, banking.FeedRevolut, c.Provider)
	assert.Equal(t, "sealed-signing", c.SigningKeyEncrypted)
	assert.Empty(t, c.KeyEncrypted)
	assert.Equal(t, banking.ConnectionPending, c.Status(now))
	assert.False(t, c.Due(now))
	assert.True(t, c.Abandoned(now.AddDate(0, 0, 30), 30*24*time.Hour), "cleared away when no key ever comes")

	require.NoError(t, c.ReplaceKey("sealed-key", now))
	assert.Equal(t, "sealed-signing", c.SigningKeyEncrypted, "the signing key stays")
	assert.Equal(t, banking.ConnectionNoAccounts, c.Status(now))

	_, err = banking.NewSigningKeyConnection("t1", "", now)
	assert.ErrorIs(t, err, banking.ErrConnectionSigningKeyRequired)
}

func TestSigningKey_SetAndRemove(t *testing.T) {
	c := keyConnection(t)
	c.Failed(now, banking.ErrConnectionSignature.Code(), false)

	require.NoError(t, c.SetSigningKey("sealed-signing", now.Add(time.Minute)))
	assert.Equal(t, "sealed-signing", c.SigningKeyEncrypted)
	assert.Nil(t, c.NextAttemptAt, "read again at the next run")
	assert.Equal(t, now.Add(time.Minute), c.UpdatedAt)
	assert.ErrorIs(t, c.SetSigningKey("", now), banking.ErrConnectionSigningKeyRequired)

	require.NoError(t, c.RemoveSigningKey(now))
	assert.Empty(t, c.SigningKeyEncrypted)

	pending, _ := banking.NewSigningKeyConnection("t1", "sealed-signing", now)
	assert.ErrorIs(t, pending.RemoveSigningKey(now), banking.ErrConnectionKeyRequired, "a connection without an API key keeps its signing key")

	eb := authorised(t)
	assert.ErrorIs(t, eb.SetSigningKey("s", now), banking.ErrConnectionWrongKind)
	assert.ErrorIs(t, eb.RemoveSigningKey(now), banking.ErrConnectionWrongKind)
}

func TestSyncFromRespectsChosenStart(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	start := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, start, banking.SyncFrom(banking.LinkedAccount{StartFrom: &start}, now))
	synced := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), banking.SyncFrom(banking.LinkedAccount{SyncedAt: &synced, StartFrom: &start}, now))
	early := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, banking.FirstSyncFrom(now), banking.SyncFrom(banking.LinkedAccount{StartFrom: &early}, now))
}

func TestExistingAccountOverlap(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	assert.Nil(t, banking.Existing(banking.Account{ID: "a"}, banking.Span{}, now))
	first, last := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	e := banking.Existing(banking.Account{ID: "a", Name: "Main"}, banking.Span{First: &first, Last: &last, Count: 40}, now)
	if assert.NotNil(t, e) && assert.NotNil(t, e.Overlap) {
		assert.Equal(t, banking.FirstSyncFrom(now), e.Overlap.From)
		assert.Equal(t, last, e.Overlap.To)
		assert.Equal(t, time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC), e.StartAfter)
	}
}

func TestBalanceCheck(t *testing.T) {
	c := banking.NewBalanceCheck(banking.ReportedBalance{AmountMinor: 1000}, 1250)
	assert.Equal(t, int64(250), c.Difference)
}
