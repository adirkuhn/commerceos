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
	// access is what the key link was last used with.
	access []bankfeed.KeyAccess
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

func (f *fakeBank) Accounts(_ context.Context, a bankfeed.KeyAccess) ([]bankfeed.Account, error) {
	f.access = append(f.access, a)
	if a.Key == "bad" {
		return nil, fmt.Errorf("%w: rejected", bankfeed.ErrKeyRejected)
	}
	return f.accounts, f.err
}

func (f *fakeBank) Feed(a bankfeed.KeyAccess) bankfeed.Feed {
	f.access = append(f.access, a)
	return f
}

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

func newMemSettings() *memSettings {
	return &memSettings{byTenant: map[string]banking.ConnectionSettings{}}
}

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
	chosen, err := svc.ChooseAccounts(adminCtx(), c.ID, ids, false)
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
	assert.ErrorIs(t, err, banking.ErrConnectionKeyRejected)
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
	assert.Equal(t, c.Provider, fd.repo.imports[0].Provider, "the reading names its provider: a feed of its own (#119)")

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

	_, err = svc.ChooseAccounts(adminCtx(), c.ID, []string{"nope"}, false)
	assert.ErrorIs(t, err, banking.ErrConnectionNotOffered)
	_, err = svc.ChooseAccounts(shopCtx(), c.ID, []string{"ext-main"}, false)
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)

	got, err := svc.ChooseAccounts(adminCtx(), c.ID, []string{"ext-main"}, false)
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

// connectKey links Revolut with a key and every account it reads.
func connectKey(t *testing.T, svc *bankingapp.Service) *banking.Connection {
	t.Helper()
	c, err := svc.ConnectKey(adminCtx(), "read-only-key")
	require.NoError(t, err)
	return chooseAll(t, svc, c)
}

func TestSyncNow_ARefusedKeyIsTriedAgainAndClearedWhenFixed(t *testing.T) {
	for cause, want := range map[error]error{
		bankfeed.ErrKeyRejected:  banking.ErrConnectionKeyRejected,
		bankfeed.ErrPermission:   banking.ErrConnectionPermission,
		bankfeed.ErrSignature:    banking.ErrConnectionSignature,
		bankfeed.ErrIPNotAllowed: banking.ErrConnectionIPNotAllowed,
		bankfeed.ErrClock:        banking.ErrConnectionClock,
		bankfeed.ErrRateLimited:  banking.ErrConnectionRateLimited,
	} {
		svc, fd := setupFeeds(t, true)
		c := connectKey(t, svc)
		fd.bank.err = fmt.Errorf("%w (Revolut's own words)", cause)

		_, err := svc.SyncNow(adminCtx(), c.ID)
		assert.ErrorIs(t, err, want)
		got := fd.conns.byID[c.ID]
		assert.Equal(t, want.(interface{ Code() string }).Code(), got.LastErrorCode, "the page says why")
		assert.Equal(t, banking.ConnectionFailing, got.Status(now))

		_, err = svc.SyncNow(adminCtx(), c.ID)
		assert.ErrorIs(t, err, want, "Sync now asks Revolut again")

		fd.bank.err = nil
		res, err := svc.SyncNow(adminCtx(), c.ID)
		require.NoError(t, err, "%v: fixed in Revolut, it works again", cause)
		assert.Equal(t, 1, res.Added)
		got = fd.conns.byID[c.ID]
		assert.Empty(t, got.LastErrorCode)
		assert.Zero(t, got.Failures)
	}
}

func TestSyncNow_AKeyMarkedExpiredByAnOlderVersionIsReadAgain(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connectKey(t, svc)
	stored := fd.conns.byID[c.ID]
	stored.Failed(now.Add(-time.Hour), banking.ErrConnectionExpired.Code(), false)
	fd.conns.byID[c.ID] = stored

	res, err := svc.SyncNow(adminCtx(), c.ID)

	require.NoError(t, err)
	assert.Equal(t, 1, res.Added)
	assert.Empty(t, fd.conns.byID[c.ID].LastErrorCode)
}

func TestSyncer_ReadsRevolutDailyWithoutDoubles(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connectKey(t, svc)

	require.NoError(t, svc.Syncer().Run(context.Background()))
	require.Len(t, fd.repo.txs, 1)
	assert.Equal(t, now.AddDate(0, 0, -90).Truncate(24*time.Hour), fd.bank.since["ext-main"], "the first read goes 90 days back")

	require.NoError(t, svc.Syncer().Run(context.Background()), "not due again the same day")
	day := now.Add(24 * time.Hour)
	svc.WithClock(func() time.Time { return day })
	fd.bank.txs["ext-main"] = append(fd.bank.txs["ext-main"],
		bankfeed.Transaction{ExternalID: "t2", BookingDate: day, AmountMinor: -1200, Currency: "EUR", Description: "INV-2026-0002"})
	require.NoError(t, svc.Syncer().Run(context.Background()))

	assert.Len(t, fd.repo.txs, 2, "the next day brings only what is new")
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), fd.bank.since["ext-main"], "with three days' overlap")
	got := fd.conns.byID[c.ID]
	assert.Equal(t, day, *got.LastSyncedAt)
	for _, a := range fd.bank.access {
		assert.Equal(t, "read-only-key", a.Key)
	}
}

func TestSyncer_RetriesARefusedKey(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connectKey(t, svc)
	fd.bank.err = fmt.Errorf("%w: 401", bankfeed.ErrKeyRejected)
	require.NoError(t, svc.Syncer().Run(context.Background()))
	assert.Equal(t, banking.ErrConnectionKeyRejected.Code(), fd.conns.byID[c.ID].LastErrorCode)

	fd.bank.err = nil
	svc.WithClock(func() time.Time { return now.Add(time.Hour) })
	require.NoError(t, svc.Syncer().Run(context.Background()))

	assert.Empty(t, fd.conns.byID[c.ID].LastErrorCode, "the key was fixed in Revolut")
	assert.Len(t, fd.repo.txs, 1)
}

func TestSigningKey_MadeFirstThenTheAPIKey(t *testing.T) {
	svc, fd := setupFeeds(t, true)

	c, err := svc.GenerateSigningKey(adminCtx(), "")

	require.NoError(t, err)
	assert.Equal(t, banking.FeedRevolut, c.Provider)
	assert.Equal(t, banking.ConnectionPending, c.Status(now))
	pem, err := crypto.Decrypt(secret, c.SigningKeyEncrypted)
	require.NoError(t, err)
	assert.Contains(t, pem, "PRIVATE KEY")
	pub := svc.SigningPublicKey(*c)
	assert.Contains(t, pub, "-----BEGIN PUBLIC KEY-----")
	assert.NotContains(t, pub, "PRIVATE")
	assert.Contains(t, fd.outbox.Subjects(), "bank.connection.signing_key_changed")
	for _, e := range fd.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "KEY-----")
	}

	linked, err := svc.ReplaceKey(adminCtx(), c.ID, " signed-key ")
	require.NoError(t, err)
	assert.Equal(t, banking.ConnectionChooseAccounts, linked.Status(now))
	assert.Equal(t, bankfeed.KeyAccess{Key: "signed-key", SigningKey: pem}, fd.bank.access[len(fd.bank.access)-1], "Revolut is asked with signed requests")

	linked = chooseAll(t, svc, linked)
	_, err = svc.SyncNow(adminCtx(), linked.ID)
	require.NoError(t, err)
	assert.Equal(t, pem, fd.bank.access[len(fd.bank.access)-1].SigningKey, "the daily reading signs too")
}

func TestSigningKey_ReplacedAndRemovedOnAConnection(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connectKey(t, svc)
	assert.Empty(t, svc.SigningPublicKey(*c))

	signed, err := svc.GenerateSigningKey(adminCtx(), c.ID)
	require.NoError(t, err)
	first := svc.SigningPublicKey(*signed)
	require.NotEmpty(t, first)
	again, err := svc.GenerateSigningKey(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.NotEqual(t, first, svc.SigningPublicKey(*again), "a new key pair")
	assert.Len(t, fd.conns.byID, 1)
	assert.Len(t, fd.conns.byID[c.ID].Accounts, 2, "the accounts stay linked")

	unsigned, err := svc.RemoveSigningKey(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Empty(t, unsigned.SigningKeyEncrypted)
	assert.Empty(t, fd.conns.byID[c.ID].SigningKeyEncrypted)

	member := tenant.WithRole(shopCtx(), tenant.RoleCustomerUser)
	_, err = svc.GenerateSigningKey(member, c.ID)
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	_, err = svc.RemoveSigningKey(member, c.ID)
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	_, err = svc.GenerateSigningKey(adminCtx(), "nope")
	assert.ErrorIs(t, err, banking.ErrConnectionNotFound)
}

func TestSigningKey_RefusedWhileConnectionsAreOff(t *testing.T) {
	svc, _ := setupFeeds(t, false)
	_, err := svc.GenerateSigningKey(adminCtx(), "")
	assert.ErrorIs(t, err, banking.ErrConnectionsOff)
}

func TestSyncNow_AKeyThatNoLongerOpensSaysSo(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connectKey(t, svc)
	stored := fd.conns.byID[c.ID]
	stored.KeyEncrypted = "sealed-with-another-secret"
	fd.conns.byID[c.ID] = stored

	_, err := svc.SyncNow(adminCtx(), c.ID)

	assert.ErrorIs(t, err, banking.ErrConnectionKeyUnreadable)
	assert.Equal(t, banking.ErrConnectionKeyUnreadable.Code(), fd.conns.byID[c.ID].LastErrorCode)
}
