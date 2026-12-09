package banking_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const secret = "test-secret"

// memConns keeps connections in memory.
type memConns struct {
	byID map[string]banking.Connection
	seq  int
}

func newMemConns() *memConns { return &memConns{byID: map[string]banking.Connection{}} }

func (m *memConns) ListConnections(context.Context) ([]banking.Connection, error) {
	var out []banking.Connection
	for _, c := range m.byID {
		out = append(out, c)
	}
	return out, nil
}

func (m *memConns) GetConnection(_ context.Context, id string) (*banking.Connection, error) {
	c, ok := m.byID[id]
	if !ok {
		return nil, banking.ErrConnectionNotFound
	}
	return &c, nil
}

func (m *memConns) ConnectionByState(_ context.Context, hash string) (*banking.Connection, error) {
	for _, c := range m.byID {
		if hash != "" && c.StateHash == hash {
			return &c, nil
		}
	}
	return nil, banking.ErrConnectionStateUnknown
}

func (m *memConns) CreateConnection(_ context.Context, c *banking.Connection) error {
	m.seq++
	c.ID = fmt.Sprintf("conn-%d", m.seq)
	m.byID[c.ID] = *c
	return nil
}

func (m *memConns) SaveConnection(_ context.Context, c *banking.Connection) error {
	old, ok := m.byID[c.ID]
	if !ok {
		return banking.ErrConnectionNotFound
	}
	c2 := *c
	c2.Accounts, c2.Offers = old.Accounts, old.Offers
	m.byID[c.ID] = c2
	return nil
}

func (m *memConns) SaveOffers(_ context.Context, id string, offers []banking.OfferedAccount) error {
	c, ok := m.byID[id]
	if !ok {
		return banking.ErrConnectionNotFound
	}
	c.Offers = append([]banking.OfferedAccount(nil), offers...)
	m.byID[id] = c
	return nil
}

func (m *memConns) DeleteConnection(_ context.Context, id string) error {
	if _, ok := m.byID[id]; !ok {
		return banking.ErrConnectionNotFound
	}
	delete(m.byID, id)
	return nil
}

func (m *memConns) LinkAccount(_ context.Context, id string, a banking.LinkedAccount) error {
	for _, c := range m.byID {
		for _, l := range c.Accounts {
			if l.AccountID == a.AccountID {
				return banking.ErrConnectionAccountTaken
			}
		}
	}
	c := m.byID[id]
	c.Accounts = append(c.Accounts, a)
	m.byID[id] = c
	return nil
}

func (m *memConns) UnlinkAccount(_ context.Context, id, accountID string) error {
	c := m.byID[id]
	for i, l := range c.Accounts {
		if l.AccountID == accountID {
			c.Accounts = append(c.Accounts[:i], c.Accounts[i+1:]...)
			m.byID[id] = c
			return nil
		}
	}
	return banking.ErrNotFound
}

func (m *memConns) MarkSynced(_ context.Context, id, accountID string, at time.Time) error {
	c := m.byID[id]
	for i := range c.Accounts {
		if c.Accounts[i].AccountID == accountID {
			c.Accounts[i].SyncedAt = &at
		}
	}
	m.byID[id] = c
	return nil
}

func (m *memConns) ListAll(context.Context) ([]banking.Connection, error) {
	var out []banking.Connection
	for _, c := range m.byID {
		out = append(out, c)
	}
	return out, nil
}

// fakeBank is a consent link and a key link at once.
type fakeBank struct {
	mu        sync.Mutex
	accounts  []bankfeed.Account
	txs       map[string][]bankfeed.Transaction
	err       error
	since     map[string]time.Time
	state     string
	closed    []string
	authorize error
}

func newFakeBank() *fakeBank {
	return &fakeBank{
		accounts: []bankfeed.Account{
			{ExternalID: "ext-main", IBAN: "NL91ABNA0417164300", Currency: "EUR", Name: "Main"},
			{ExternalID: "ext-savings", IBAN: "NL20INGB0001234567", Currency: "EUR"},
		},
		txs: map[string][]bankfeed.Transaction{
			"ext-main": {{ExternalID: "t1", BookingDate: now, AmountMinor: 2500, Currency: "EUR", Description: "payment"}},
		},
		since: map[string]time.Time{},
	}
}

func (f *fakeBank) Banks(context.Context, string) ([]bankfeed.Bank, error) {
	return []bankfeed.Bank{{Name: "Example Bank", Country: "NL", MaxConsent: 400 * 24 * time.Hour}}, f.err
}

func (f *fakeBank) Authorize(_ context.Context, a bankfeed.Authorization) (string, error) {
	f.state = a.State
	if f.authorize != nil {
		return "", f.authorize
	}
	return "https://bank.example.com/auth?state=" + a.State, nil
}

func (f *fakeBank) Session(_ context.Context, code string) (bankfeed.Session, error) {
	if f.err != nil {
		return bankfeed.Session{}, f.err
	}
	return bankfeed.Session{ID: "session-" + code, ValidUntil: now.AddDate(0, 0, 180), Accounts: f.accounts}, nil
}

func (f *fakeBank) Close(_ context.Context, id string) error {
	f.closed = append(f.closed, id)
	return nil
}

func (f *fakeBank) Transactions(_ context.Context, account string, since time.Time) ([]bankfeed.Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.since[account] = since
	if f.err != nil {
		return nil, f.err
	}
	return f.txs[account], nil
}

func (f *fakeBank) Accounts(_ context.Context, key string) ([]bankfeed.Account, error) {
	if key == "bad" {
		return nil, fmt.Errorf("%w: rejected", bankfeed.ErrExpired)
	}
	return f.accounts, f.err
}

func (f *fakeBank) Feed(key string) bankfeed.Feed { return f }

type memNotifier struct {
	got []appnotifications.CreateNotificationInput
}

func (n *memNotifier) Execute(_ context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	n.got = append(n.got, in)
	return &notificationsDomain.Notification{}, nil
}

type feedDeps struct {
	deps
	conns    *memConns
	bank     *fakeBank
	notifier *memNotifier
	settings *memSettings
	app      *fakeApp
}

// memSettings keeps each shop's connection settings in memory.
type memSettings struct {
	byTenant map[string]banking.ConnectionSettings
}

func newMemSettings() *memSettings { return &memSettings{byTenant: map[string]banking.ConnectionSettings{}} }

func (m *memSettings) GetSettings(ctx context.Context) (*banking.ConnectionSettings, error) {
	id := tenant.IDFromContext(ctx)
	if s, ok := m.byTenant[id]; ok {
		return &s, nil
	}
	return banking.DefaultConnectionSettings(id), nil
}

func (m *memSettings) SaveSettings(_ context.Context, s *banking.ConnectionSettings) error {
	m.byTenant[s.TenantID] = *s
	return nil
}

// fakeApp records the Enable Banking applications links were made for.
type fakeApp struct {
	made    []bankingapp.EnableBankingApp
	checked []bankingapp.EnableBankingApp
	err     error
}

const ebAppID = "0b1f6c1e-2f0a-4c55-9a7e-3d1c2b4a5e6f"

// shopSettings turns a shop's connections on or off, with an Enable
// Banking application set up.
func shopSettings(t *testing.T, settings *memSettings, enabled bool) {
	t.Helper()
	s := banking.DefaultConnectionSettings(tenantID)
	require.NoError(t, s.Update(enabled, ebAppID, banking.DefaultCleanupDays, now))
	sealed, err := crypto.Encrypt(secret, "app-key-pem")
	require.NoError(t, err)
	s.SetEnableBankingKey(sealed, now)
	settings.byTenant[tenantID] = *s
}

func setupFeeds(t *testing.T, enabled bool) (*bankingapp.Service, feedDeps) {
	svc, d := setup(t)
	fd := feedDeps{deps: d, conns: newMemConns(), bank: newFakeBank(), notifier: &memNotifier{}, settings: newMemSettings(), app: &fakeApp{}}
	shopSettings(t, fd.settings, enabled)
	svc.WithFeeds(bankingapp.Feeds{
		Consent: func(_ context.Context, app bankingapp.EnableBankingApp) (bankfeed.ConsentLink, error) {
			fd.app.made = append(fd.app.made, app)
			return fd.bank, nil
		},
		Check: func(_ context.Context, app bankingapp.EnableBankingApp) error {
			fd.app.checked = append(fd.app.checked, app)
			return fd.app.err
		},
		Keys:        fd.bank,
		Secret:      secret,
		RedirectURL: "https://shop.example.com/bank/connections/callback",
	}, fd.conns, fd.settings, fd.notifier)
	return svc, fd
}

func adminCtx() context.Context { return tenant.WithRole(shopCtx(), tenant.RoleCustomerAdmin) }

// connect gives a consent and links every account the bank offers.
func connect(t *testing.T, svc *bankingapp.Service, fd feedDeps) *banking.Connection {
	t.Helper()
	_, err := svc.StartConsent(adminCtx(), "nl", "Example Bank", "")
	require.NoError(t, err)
	c, err := svc.CompleteConsent(adminCtx(), fd.bank.state, "code-1")
	require.NoError(t, err)
	return chooseAll(t, svc, c)
}

func chooseAll(t *testing.T, svc *bankingapp.Service, c *banking.Connection) *banking.Connection {
	t.Helper()
	var ids []string
	for _, o := range c.Offers {
		ids = append(ids, o.ExternalID)
	}
	chosen, err := svc.ChooseAccounts(adminCtx(), c.ID, ids)
	require.NoError(t, err)
	return chosen
}

func TestConnections_OffRefusesEverything(t *testing.T) {
	svc, _ := setupFeeds(t, false)

	av, err := svc.Availability(adminCtx())
	require.NoError(t, err)
	assert.Equal(t, bankingapp.Availability{}, av)
	_, err = svc.Banks(adminCtx(), "NL")
	assert.ErrorIs(t, err, banking.ErrConnectionsOff)
	_, err = svc.StartConsent(adminCtx(), "NL", "Example Bank", "")
	assert.ErrorIs(t, err, banking.ErrConnectionsOff)
	_, err = svc.ConnectKey(adminCtx(), "key")
	assert.ErrorIs(t, err, banking.ErrConnectionsOff, "a Revolut key is switched off too")
	_, err = svc.SyncNow(adminCtx(), "conn-1")
	assert.ErrorIs(t, err, banking.ErrConnectionsOff)
}

func TestConnections_NoEnableBankingSetUp(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	s := fd.settings.byTenant[tenantID]
	s.RemoveEnableBankingKey(now)
	fd.settings.byTenant[tenantID] = s

	av, err := svc.Availability(adminCtx())
	require.NoError(t, err)
	assert.Equal(t, bankingapp.Availability{Enabled: true, Revolut: true}, av)
	_, err = svc.StartConsent(adminCtx(), "NL", "Example Bank", "")
	assert.ErrorIs(t, err, banking.ErrConnectionNotSetUp)
}

func TestConnections_InstallationWithoutEnableBanking(t *testing.T) {
	svc, _ := setup(t)
	settings := newMemSettings()
	shopSettings(t, settings, true)
	svc.WithFeeds(bankingapp.Feeds{Keys: newFakeBank(), Secret: secret}, newMemConns(), settings, nil)

	av, err := svc.Availability(adminCtx())
	require.NoError(t, err)
	assert.Equal(t, bankingapp.Availability{Enabled: true, Revolut: true}, av)
}

func TestConnections_EnableBankingUsesTheShopsApplication(t *testing.T) {
	svc, fd := setupFeeds(t, true)

	_, err := svc.Banks(adminCtx(), "NL")

	require.NoError(t, err)
	require.Len(t, fd.app.made, 1)
	assert.Equal(t, bankingapp.EnableBankingApp{AppID: ebAppID, KeyPEM: "app-key-pem"}, fd.app.made[0])
	av, err := svc.Availability(adminCtx())
	require.NoError(t, err)
	assert.Equal(t, bankingapp.Availability{Enabled: true, EnableBanking: true, Revolut: true}, av)
}

func TestConsent_LinksTheAccountWithItsIBANAndMakesTheOther(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	existing, err := svc.CreateAccount(adminCtx(), mainAccount())
	require.NoError(t, err)

	url, err := svc.StartConsent(adminCtx(), "nl", "Example Bank", "")
	require.NoError(t, err)
	assert.Contains(t, url, "state="+fd.bank.state)
	require.Len(t, fd.conns.byID, 1)
	for _, c := range fd.conns.byID {
		assert.NotEqual(t, fd.bank.state, c.StateHash, "only the state's hash is kept")
		assert.Equal(t, banking.ConnectionPending, c.Status(now))
	}

	c, err := svc.CompleteConsent(adminCtx(), fd.bank.state, "code-1")

	require.NoError(t, err)
	assert.Equal(t, "session-code-1", c.SessionID)
	assert.Equal(t, now.AddDate(0, 0, 180), *c.ValidUntil)
	assert.Empty(t, c.Accounts, "nothing is linked before the shop chooses")
	require.Len(t, c.Offers, 2)
	assert.Equal(t, banking.ConnectionChooseAccounts, c.Status(now))
	c = chooseAll(t, svc, c)
	require.Len(t, c.Accounts, 2)
	assert.Empty(t, fd.conns.byID[c.ID].Offers, "the offer is forgotten")
	assert.Equal(t, existing.ID, c.Accounts[0].AccountID, "the account with the IBAN is read into")
	made := fd.repo.accounts[c.Accounts[1].AccountID]
	assert.Equal(t, "NL20INGB0001234567", made.IBAN)
	assert.Equal(t, "Example Bank EUR", made.Name)
	for _, e := range fd.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "NL91", "no IBANs in events")
		assert.NotContains(t, fmt.Sprint(e.Payload), "Example Bank")
	}

	_, err = svc.CompleteConsent(adminCtx(), fd.bank.state, "code-2")
	assert.ErrorIs(t, err, banking.ErrConnectionStateUnknown, "a state answers once")
}

func TestConsent_FailedAuthoriseLeavesNothing(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	fd.bank.authorize = fmt.Errorf("%w: bank down", bankfeed.ErrFailed)

	_, err := svc.StartConsent(adminCtx(), "NL", "Example Bank", "")

	assert.ErrorIs(t, err, banking.ErrConnectionFailed)
	assert.Empty(t, fd.conns.byID)
}

func TestConsent_RenewKeepsTheAccountsAndClosesTheOldConsent(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)

	_, err := svc.StartConsent(adminCtx(), "NL", "Example Bank", c.ID)
	require.NoError(t, err)
	renewed, err := svc.CompleteConsent(adminCtx(), fd.bank.state, "code-2")

	require.NoError(t, err)
	assert.Equal(t, c.ID, renewed.ID)
	assert.Equal(t, "session-code-2", renewed.SessionID)
	assert.Len(t, renewed.Accounts, 2)
	assert.Equal(t, []string{"session-code-1"}, fd.bank.closed)
}

func TestConnectKey_SealsTheKey(t *testing.T) {
	svc, fd := setupFeeds(t, true)

	c, err := svc.ConnectKey(adminCtx(), "  read-only-key ")

	require.NoError(t, err)
	assert.Equal(t, banking.FeedRevolut, c.Provider)
	assert.NotContains(t, c.KeyEncrypted, "read-only-key")
	plain, err := crypto.Decrypt(secret, c.KeyEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "read-only-key", plain)
	assert.Empty(t, c.Accounts)
	assert.Len(t, c.Offers, 2)
	for _, e := range fd.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "read-only-key")
	}

	_, err = svc.ConnectKey(adminCtx(), "bad")
	assert.ErrorIs(t, err, banking.ErrConnectionExpired)
	_, err = svc.ConnectKey(adminCtx(), " ")
	assert.ErrorIs(t, err, banking.ErrConnectionKeyRequired)
}

func TestSyncNow_StoresNewTransactionsOnceAndMatchesLikeAnImport(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)

	res, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Added)

	again, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, again.Added)
	assert.Equal(t, 1, again.Skipped)

	var stored []banking.Transaction
	for _, tx := range fd.repo.txs {
		stored = append(stored, tx)
	}
	require.Len(t, stored, 1)
	assert.Equal(t, banking.SourceAPI, stored[0].Source)
	assert.Equal(t, bankingapp.FormatAPI, fd.repo.imports[0].Format)

	got := fd.conns.byID[c.ID]
	assert.NotNil(t, got.LastSyncedAt)
	require.NotNil(t, got.Accounts[0].SyncedAt)
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), fd.bank.since["ext-main"], "the second read overlaps the first")
}

func TestSyncNow_Refused(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	_, err := svc.StartConsent(adminCtx(), "NL", "Example Bank", "")
	require.NoError(t, err)
	var pending string
	for id := range fd.conns.byID {
		pending = id
	}
	_, err = svc.SyncNow(adminCtx(), pending)
	assert.ErrorIs(t, err, banking.ErrConnectionNotAuthorised)

	_, err = svc.SyncNow(adminCtx(), "nope")
	assert.ErrorIs(t, err, banking.ErrConnectionNotFound)
}

func TestSyncer_FailingConnectionBacksOffAndTellsOnce(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	connect(t, svc, fd)
	fd.bank.err = fmt.Errorf("%w: 500 from the bank", bankfeed.ErrFailed)

	require.NoError(t, svc.Syncer().Run(context.Background()))
	require.NoError(t, svc.Syncer().Run(context.Background()), "not due again yet")

	require.Len(t, fd.notifier.got, 1)
	assert.Equal(t, notificationsDomain.TypeBankConnectionFailing, fd.notifier.got[0].Type)
	for _, c := range fd.conns.byID {
		assert.Equal(t, 1, c.Failures)
		assert.Equal(t, banking.ErrConnectionFailed.Code(), c.LastErrorCode)
		assert.Equal(t, banking.ConnectionFailing, c.Status(now))
	}
}

func TestSyncer_RateLimitWaitsADay(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)
	fd.bank.err = fmt.Errorf("%w: 429", bankfeed.ErrRateLimited)

	require.NoError(t, svc.Syncer().Run(context.Background()))

	got := fd.conns.byID[c.ID]
	assert.Equal(t, banking.ErrConnectionRateLimited.Code(), got.LastErrorCode)
	assert.Equal(t, now.Add(24*time.Hour), *got.NextAttemptAt)
}

func TestSyncer_WarnsOfAnEndingConsentOnce(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)
	end := now.AddDate(0, 0, 5)
	stored := fd.conns.byID[c.ID]
	stored.ValidUntil = &end
	stored.LastSyncedAt = &now
	fd.conns.byID[c.ID] = stored

	require.NoError(t, svc.Syncer().Run(context.Background()))
	require.NoError(t, svc.Syncer().Run(context.Background()))

	require.Len(t, fd.notifier.got, 1)
	assert.Equal(t, notificationsDomain.TypeBankConsentExpiring, fd.notifier.got[0].Type)
	assert.Equal(t, "2026-12-09", fd.notifier.got[0].Params["date"])
}

func TestSyncer_SkipsAShopThatTurnedConnectionsOff(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	connect(t, svc, fd)
	shopSettings(t, fd.settings, false)

	require.NoError(t, svc.Syncer().Run(context.Background()))

	assert.Empty(t, fd.bank.since)
	assert.Empty(t, fd.notifier.got)
}

func TestDisconnect_ClosesTheConsentAndKeepsTheTransactions(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)
	_, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)

	require.NoError(t, svc.Disconnect(adminCtx(), c.ID))

	assert.Empty(t, fd.conns.byID)
	assert.Equal(t, []string{"session-code-1"}, fd.bank.closed)
	assert.Len(t, fd.repo.txs, 1)
	assert.True(t, strings.HasPrefix(fd.outbox.Subjects()[len(fd.outbox.Subjects())-1], "bank.connection.deleted"))
}

func TestChooseAccounts_LinksOnlyTheTickedOnes(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	_, err := svc.StartConsent(adminCtx(), "nl", "Example Bank", "")
	require.NoError(t, err)
	c, err := svc.CompleteConsent(adminCtx(), fd.bank.state, "code-1")
	require.NoError(t, err)

	_, err = svc.ChooseAccounts(adminCtx(), c.ID, []string{"nope"})
	assert.ErrorIs(t, err, banking.ErrConnectionNotOffered)
	_, err = svc.ChooseAccounts(shopCtx(), c.ID, []string{"ext-main"})
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)

	got, err := svc.ChooseAccounts(adminCtx(), c.ID, []string{"ext-main"})
	require.NoError(t, err)
	require.Len(t, got.Accounts, 1)
	assert.Equal(t, "ext-main", got.Accounts[0].ExternalID)
	assert.Empty(t, got.Offers)
	assert.Len(t, fd.repo.accounts, 1, "no account is made for the one left out")
	assert.Contains(t, fd.outbox.Subjects(), "bank.connection.accounts_chosen")

	res, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Added)
	_, read := fd.bank.since["ext-savings"]
	assert.False(t, read, "the account left out is not read")

	// Renewing the consent offers only what is not linked yet.
	_, err = svc.StartConsent(adminCtx(), "NL", "Example Bank", c.ID)
	require.NoError(t, err)
	renewed, err := svc.CompleteConsent(adminCtx(), fd.bank.state, "code-2")
	require.NoError(t, err)
	require.Len(t, renewed.Offers, 1)
	assert.Equal(t, "ext-savings", renewed.Offers[0].ExternalID)
	assert.Len(t, renewed.Accounts, 1, "what was linked stays linked")
}

func TestSyncer_ClearsAbandonedConnections(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	working := connect(t, svc, fd)
	_, err := svc.StartConsent(adminCtx(), "NL", "Example Bank", "")
	require.NoError(t, err)
	var pending string
	for id, c := range fd.conns.byID {
		if id != working.ID {
			pending = c.ID
		}
	}
	ended := fd.conns.byID[working.ID]
	gone := now.AddDate(0, 0, -banking.DefaultCleanupDays)
	ended.ValidUntil = &gone
	fd.conns.byID[working.ID] = ended

	require.NoError(t, svc.Syncer().Run(context.Background()))
	assert.NotContains(t, fd.conns.byID, working.ID, "ended 30 days ago")
	assert.Contains(t, fd.conns.byID, pending, "started today")
	assert.Equal(t, []string{"session-code-1"}, fd.bank.closed)

	later := now.AddDate(0, 0, banking.DefaultCleanupDays)
	svc.WithClock(func() time.Time { return later })
	shopSettings(t, fd.settings, false)
	require.NoError(t, svc.Syncer().Run(context.Background()))
	assert.Empty(t, fd.conns.byID, "also while connections are off")
	assert.Contains(t, fd.outbox.Subjects(), "bank.connection.deleted")
}

func TestSyncer_CleanupFollowsTheShopsDays(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	_, err := svc.StartConsent(adminCtx(), "NL", "Example Bank", "")
	require.NoError(t, err)
	st := fd.settings.byTenant[tenantID]
	require.NoError(t, st.Update(true, ebAppID, 2, now))
	fd.settings.byTenant[tenantID] = st

	svc.WithClock(func() time.Time { return now.AddDate(0, 0, 1) })
	require.NoError(t, svc.Syncer().Run(context.Background()))
	assert.Len(t, fd.conns.byID, 1)
	svc.WithClock(func() time.Time { return now.AddDate(0, 0, 2) })
	require.NoError(t, svc.Syncer().Run(context.Background()))
	assert.Empty(t, fd.conns.byID)
}

func TestConnections_OnlyOwnersAndAdmins(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)
	member := tenant.WithRole(shopCtx(), tenant.RoleCustomerUser)

	_, err := svc.StartConsent(member, "NL", "Example Bank", "")
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	_, err = svc.ConnectKey(member, "key")
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	_, err = svc.SyncNow(member, c.ID)
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	assert.ErrorIs(t, svc.Disconnect(member, c.ID), banking.ErrConnectionForbidden)
	list, err := svc.ListConnections(member)
	require.NoError(t, err, "anyone may see them")
	assert.Len(t, list, 1)
}
