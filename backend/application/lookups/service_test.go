package lookups_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	applookups "github.com/adirkuhn/commerceos/application/lookups"
	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const (
	tenantID = "11111111-1111-1111-1111-111111111111"
	secret   = "test-secret"
	kvkKey   = "l7xxexample0000000000000000000000000"
)

var now = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 50; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// memStore keeps settings and checks in memory.
type memStore struct {
	settings *lookups.Settings
	checks   map[string]lookups.VATCheck
}

func (m *memStore) GetSettings(context.Context) (*lookups.Settings, error) {
	if m.settings == nil {
		return lookups.DefaultSettings(tenantID), nil
	}
	s := *m.settings
	return &s, nil
}

func (m *memStore) SaveSettings(_ context.Context, s *lookups.Settings) error {
	c := *s
	m.settings = &c
	return nil
}

func (m *memStore) SaveCheck(_ context.Context, c *lookups.VATCheck) error {
	m.checks[c.VATNumber] = *c
	return nil
}

func (m *memStore) GetCheck(_ context.Context, n string) (*lookups.VATCheck, error) {
	c, ok := m.checks[n]
	if !ok {
		return nil, lookups.ErrVATCheckNotFound
	}
	return &c, nil
}

func (m *memStore) Checks(_ context.Context, ns []string) (map[string]lookups.VATCheck, error) {
	out := map[string]lookups.VATCheck{}
	for _, n := range ns {
		if c, ok := m.checks[n]; ok {
			out[n] = c
		}
	}
	return out, nil
}

type fakeVIES struct {
	asked  []lookups.VATNumber
	answer lookups.VIESAnswer
	err    error
}

func (f *fakeVIES) Check(_ context.Context, v lookups.VATNumber) (lookups.VIESAnswer, error) {
	f.asked = append(f.asked, v)
	return f.answer, f.err
}

type fakeKVK struct {
	access   []lookups.KVKAccess
	searched []lookups.KVKQuery
	profiles []string
	err      error
}

func (f *fakeKVK) Search(_ context.Context, a lookups.KVKAccess, q lookups.KVKQuery) ([]lookups.KVKResult, error) {
	f.access = append(f.access, a)
	f.searched = append(f.searched, q)
	if f.err != nil {
		return nil, f.err
	}
	return []lookups.KVKResult{{KVKNumber: "12345678", Name: "Example Shop B.V.", Main: true}}, nil
}

func (f *fakeKVK) Profile(_ context.Context, a lookups.KVKAccess, n, est string) (*lookups.KVKProfile, error) {
	f.access = append(f.access, a)
	f.profiles = append(f.profiles, n+"/"+est)
	if f.err != nil {
		return nil, f.err
	}
	return &lookups.KVKProfile{KVKNumber: n, EstablishmentNumber: est, Name: "Example Shop B.V."}, nil
}

type fakeWebsite struct {
	searched []lookups.KVKQuery
	profiles []string
	err      error
}

func (f *fakeWebsite) Search(_ context.Context, q lookups.KVKQuery) ([]lookups.KVKResult, error) {
	f.searched = append(f.searched, q)
	if f.err != nil {
		return nil, f.err
	}
	return []lookups.KVKResult{{KVKNumber: "87654321", Name: "Example Bakery", Main: true}}, nil
}

func (f *fakeWebsite) Profile(_ context.Context, n, est string) (*lookups.KVKProfile, error) {
	f.profiles = append(f.profiles, n+"/"+est)
	if f.err != nil {
		return nil, f.err
	}
	return &lookups.KVKProfile{KVKNumber: n, EstablishmentNumber: est, Name: "Example Bakery"}, nil
}

type fixture struct {
	svc     *applookups.Service
	store   *memStore
	vies    *fakeVIES
	kvk     *fakeKVK
	website *fakeWebsite
	outbox  *eventrecordtest.Outbox
}

func setup(t *testing.T) fixture {
	f := fixture{store: &memStore{checks: map[string]lookups.VATCheck{}}, vies: &fakeVIES{}, kvk: &fakeKVK{}, website: &fakeWebsite{},
		outbox: &eventrecordtest.Outbox{}}
	f.svc = applookups.NewService(mockDB(t), f.store, f.store, f.vies, f.kvk, f.website, secret, f.outbox).WithClock(func() time.Time { return now })
	return f
}

func shopCtx() context.Context  { return tenant.WithTenantID(context.Background(), tenantID) }
func adminCtx() context.Context { return tenant.WithRole(shopCtx(), tenant.RoleCustomerAdmin) }
func staffCtx() context.Context { return tenant.WithRole(shopCtx(), tenant.RoleCustomerUser) }

func (f fixture) switchOn(t *testing.T) {
	t.Helper()
	_, err := f.svc.UpdateSettings(adminCtx(), true, true, lookups.KVKProduction)
	require.NoError(t, err)
	_, err = f.svc.SetKVKKey(adminCtx(), kvkKey)
	require.NoError(t, err)
	f.outbox.Events = nil
}

func TestSettings_OffByDefault(t *testing.T) {
	f := setup(t)
	v, err := f.svc.Settings(adminCtx())
	require.NoError(t, err)
	assert.Equal(t, applookups.SettingsView{KVKEnvironment: lookups.KVKProduction}, *v, "the website search is off too")

	av, err := f.svc.Availability(staffCtx())
	require.NoError(t, err)
	assert.Equal(t, applookups.Availability{}, av)
}

func TestSettings_AdminsOnly(t *testing.T) {
	f := setup(t)
	_, err := f.svc.Settings(staffCtx())
	assert.ErrorIs(t, err, lookups.ErrForbidden)
	_, err = f.svc.UpdateSettings(staffCtx(), true, true, lookups.KVKProduction)
	assert.ErrorIs(t, err, lookups.ErrForbidden)
	_, err = f.svc.SetKVKKey(staffCtx(), kvkKey)
	assert.ErrorIs(t, err, lookups.ErrForbidden)
	_, err = f.svc.RemoveKVKKey(staffCtx())
	assert.ErrorIs(t, err, lookups.ErrForbidden)
	assert.ErrorIs(t, f.svc.TestKVK(staffCtx()), lookups.ErrForbidden)
	_, err = f.svc.SetKVKWebsite(staffCtx(), true)
	assert.ErrorIs(t, err, lookups.ErrForbidden)
	assert.ErrorIs(t, f.svc.CheckKVKWebsite(staffCtx()), lookups.ErrForbidden)
	assert.Empty(t, f.outbox.Events)
	assert.Empty(t, f.website.searched)
}

func TestSettings_KeyIsSealedAndNeverShown(t *testing.T) {
	f := setup(t)
	v, err := f.svc.UpdateSettings(adminCtx(), true, true, lookups.KVKTest)
	require.NoError(t, err)
	assert.True(t, v.VIESEnabled)
	assert.True(t, v.KVKEnabled)
	assert.False(t, v.KVKReady, "no key yet")

	v, err = f.svc.SetKVKKey(adminCtx(), "  "+kvkKey+" ")
	require.NoError(t, err)
	assert.True(t, v.KVKReady)
	require.NotNil(t, v.KVKKeySetAt)
	assert.Equal(t, lookups.KVKKeyFingerprint(kvkKey), v.KVKKeyFingerprint)
	assert.NotContains(t, fmt.Sprintf("%+v", *v), kvkKey)

	stored := f.store.settings.KVKKeyEncrypted
	assert.NotContains(t, stored, kvkKey)
	plain, err := crypto.Decrypt(secret, stored)
	require.NoError(t, err)
	assert.Equal(t, kvkKey, plain)

	_, err = f.svc.SetKVKKey(adminCtx(), "not a key")
	assert.ErrorIs(t, err, lookups.ErrKVKKeyInvalid)

	v, err = f.svc.RemoveKVKKey(adminCtx())
	require.NoError(t, err)
	assert.False(t, v.KVKReady)
	assert.Empty(t, v.KVKKeyFingerprint)

	require.Equal(t, []string{"settings.lookup_settings.updated", "settings.lookup_settings.updated", "settings.lookup_settings.updated"}, f.outbox.Subjects())
	for _, e := range f.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), kvkKey)
		assert.NotContains(t, fmt.Sprint(e.Payload), "l7xx")
	}
	assert.Equal(t, "kvk_key_set", f.outbox.Events[1].Payload["data"].(map[string]any)["change"])
}

func TestTestKVK_WorksWhileOffButNeedsAKey(t *testing.T) {
	f := setup(t)
	assert.ErrorIs(t, f.svc.TestKVK(adminCtx()), lookups.ErrKVKNotSetUp)

	_, err := f.svc.SetKVKKey(adminCtx(), kvkKey)
	require.NoError(t, err)
	require.NoError(t, f.svc.TestKVK(adminCtx()))
	require.Len(t, f.kvk.access, 1)
	assert.Equal(t, lookups.KVKAccess{Key: kvkKey, Environment: lookups.KVKProduction}, f.kvk.access[0])

	f.kvk.err = lookups.ErrKVKKeyRejected
	assert.ErrorIs(t, f.svc.TestKVK(adminCtx()), lookups.ErrKVKKeyRejected)
}

func TestCheckVAT_OffRefuses(t *testing.T) {
	f := setup(t)
	_, err := f.svc.CheckVAT(staffCtx(), "NL123456782B01")
	assert.ErrorIs(t, err, lookups.ErrVIESOff)
	assert.Empty(t, f.vies.asked)
}

func TestCheckVAT_KeepsTheAnswerWithoutPersonalDataInEvents(t *testing.T) {
	f := setup(t)
	f.switchOn(t)
	f.vies.answer = lookups.VIESAnswer{Valid: true, Name: "EXAMPLE SHOP B.V.", Address: "VOORBEELDSTRAAT 1"}

	r, err := f.svc.CheckVAT(staffCtx(), "nl 1234.56782 b01")
	require.NoError(t, err)
	assert.Equal(t, "NL123456782B01", r.VATNumber)
	assert.True(t, r.Valid)
	assert.Equal(t, "EXAMPLE SHOP B.V.", r.Name)
	assert.Equal(t, now, r.CheckedAt)
	require.Len(t, f.vies.asked, 1)
	assert.Equal(t, "NL", f.vies.asked[0].Country)

	got, err := f.svc.VATCheck(staffCtx(), "NL123456782B01")
	require.NoError(t, err)
	assert.True(t, got.Valid)

	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "settings.vat_check.recorded", e.Subject)
	text := fmt.Sprint(e.Payload)
	for _, private := range []string{"123456782", "EXAMPLE", "VOORBEELD"} {
		assert.NotContains(t, text, private)
	}
}

func TestCheckVAT_DownKeepsNothing(t *testing.T) {
	f := setup(t)
	f.switchOn(t)
	f.vies.err = lookups.ErrVIESUnavailable

	_, err := f.svc.CheckVAT(staffCtx(), "DE123456789")
	assert.ErrorIs(t, err, lookups.ErrVIESUnavailable)
	assert.Empty(t, f.store.checks)
	assert.Empty(t, f.outbox.Events)
}

func TestCheckVAT_BadNumberAsksNobody(t *testing.T) {
	f := setup(t)
	f.switchOn(t)
	_, err := f.svc.CheckVAT(staffCtx(), "US123456789")
	assert.ErrorIs(t, err, lookups.ErrVATNumberInvalid)
	assert.Empty(t, f.vies.asked)
}

func TestVATCheck_NeverChecked(t *testing.T) {
	f := setup(t)
	_, err := f.svc.VATCheck(staffCtx(), "NL123456782B01")
	assert.ErrorIs(t, err, lookups.ErrVATCheckNotFound)
}

func TestVATChecks_ByNumberForTheEUSalesListing(t *testing.T) {
	f := setup(t)
	f.switchOn(t)
	f.vies.answer = lookups.VIESAnswer{Valid: true}
	_, err := f.svc.CheckVAT(staffCtx(), "DE123456789")
	require.NoError(t, err)

	checks, err := f.svc.Checks(shopCtx(), []string{"de 123456789", "BE0123456789"})
	require.NoError(t, err)
	assert.Len(t, checks, 1)
	assert.True(t, checks["DE123456789"].Valid)
}

func TestKVK_OffOrWithoutKeyRefuses(t *testing.T) {
	f := setup(t)
	_, err := f.svc.SearchKVK(staffCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKOff)

	_, err = f.svc.UpdateSettings(adminCtx(), false, true, lookups.KVKProduction)
	require.NoError(t, err)
	_, err = f.svc.SearchKVK(staffCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKNotSetUp)
	_, err = f.svc.KVKProfile(staffCtx(), "12345678", "")
	assert.ErrorIs(t, err, lookups.ErrKVKNotSetUp)
	assert.Empty(t, f.kvk.searched)
}

func TestKVK_SearchAndProfile(t *testing.T) {
	f := setup(t)
	f.switchOn(t)

	res, err := f.svc.SearchKVK(staffCtx(), " 1234 5678 ")
	require.NoError(t, err)
	require.Len(t, res, 1)
	assert.Equal(t, lookups.KVKQuery{KVKNumber: "12345678"}, f.kvk.searched[0])
	assert.Equal(t, kvkKey, f.kvk.access[0].Key)

	p, err := f.svc.KVKProfile(staffCtx(), "12345678", "000012345678")
	require.NoError(t, err)
	assert.Equal(t, "Example Shop B.V.", p.Name)

	_, err = f.svc.KVKProfile(staffCtx(), "123", "")
	assert.ErrorIs(t, err, lookups.ErrKVKNumberInvalid)
	_, err = f.svc.SearchKVK(staffCtx(), "x")
	assert.ErrorIs(t, err, lookups.ErrKVKQueryInvalid)
	assert.Empty(t, f.outbox.Events, "a search records nothing")
}

func TestKVK_RateLimitedPerShop(t *testing.T) {
	f := setup(t)
	f.switchOn(t)
	f.svc.WithLimit(2, time.Minute)

	for i := 0; i < 2; i++ {
		_, err := f.svc.SearchKVK(staffCtx(), "Example")
		require.NoError(t, err)
	}
	_, err := f.svc.SearchKVK(staffCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKRateLimited)
	assert.Len(t, f.kvk.searched, 2)

	// VIES has its own count.
	f.vies.answer = lookups.VIESAnswer{Valid: true}
	_, err = f.svc.CheckVAT(staffCtx(), "DE123456789")
	require.NoError(t, err)
}

func TestLimiter_WindowSlides(t *testing.T) {
	clock := now
	l := applookups.NewLimiter(2, time.Minute, func() time.Time { return clock })
	assert.True(t, l.Allow("a"))
	assert.True(t, l.Allow("a"))
	assert.False(t, l.Allow("a"))
	assert.True(t, l.Allow("b"), "per key")
	clock = clock.Add(61 * time.Second)
	assert.True(t, l.Allow("a"))
}

func otherShopCtx() context.Context {
	return tenant.WithTenantID(context.Background(), "22222222-2222-2222-2222-222222222222")
}

func TestKVKWebsite_SwitchRecordsTheChange(t *testing.T) {
	f := setup(t)
	v, err := f.svc.SetKVKWebsite(adminCtx(), true)
	require.NoError(t, err)
	assert.True(t, v.KVKWebsiteEnabled)
	assert.Equal(t, lookups.KVKSourceWebsite, v.KVKSource)
	assert.True(t, f.store.settings.KVKWebsiteEnabled, "kept per shop")

	_, err = f.svc.SetKVKWebsite(adminCtx(), false)
	require.NoError(t, err)
	require.Len(t, f.outbox.Events, 2)
	on, off := f.outbox.Events[0], f.outbox.Events[1]
	assert.Equal(t, "settings.lookup_settings.updated", on.Subject)
	assert.Equal(t, "kvk_website_enabled", on.Payload["data"].(map[string]any)["change"])
	assert.Equal(t, map[string][2]any{"kvk_website_enabled": {false, true}}, on.Changes())
	assert.Equal(t, "kvk_website_disabled", off.Payload["data"].(map[string]any)["change"])
	assert.Equal(t, map[string][2]any{"kvk_website_enabled": {true, false}}, off.Changes())
}

func TestKVKWebsite_UsedOnlyWhileTheAPIIsNotReady(t *testing.T) {
	f := setup(t)
	_, err := f.svc.SearchKVK(staffCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKOff, "neither source: no lookup")

	_, err = f.svc.SetKVKWebsite(adminCtx(), true)
	require.NoError(t, err)
	av, err := f.svc.Availability(staffCtx())
	require.NoError(t, err)
	assert.Equal(t, applookups.Availability{KVK: true, KVKSource: lookups.KVKSourceWebsite}, av)

	res, err := f.svc.SearchKVK(staffCtx(), " 8765 4321 ")
	require.NoError(t, err)
	assert.Equal(t, "Example Bakery", res[0].Name)
	assert.Equal(t, []lookups.KVKQuery{{KVKNumber: "87654321"}}, f.website.searched)
	p, err := f.svc.KVKProfile(staffCtx(), "87654321", "000000000003")
	require.NoError(t, err)
	assert.Equal(t, "Example Bakery", p.Name)
	assert.Equal(t, []string{"87654321/000000000003"}, f.website.profiles)

	// The API on without a key is not ready: still the website.
	_, err = f.svc.UpdateSettings(adminCtx(), false, true, lookups.KVKProduction)
	require.NoError(t, err)
	_, err = f.svc.SearchKVK(staffCtx(), "Example")
	require.NoError(t, err)
	assert.Len(t, f.website.searched, 2)
	assert.Empty(t, f.kvk.searched)

	// Once the API is ready it is used, and a failing API search does not
	// move on to the website.
	_, err = f.svc.SetKVKKey(adminCtx(), kvkKey)
	require.NoError(t, err)
	av, err = f.svc.Availability(staffCtx())
	require.NoError(t, err)
	assert.Equal(t, lookups.KVKSourceAPI, av.KVKSource)
	_, err = f.svc.SearchKVK(staffCtx(), "Example")
	require.NoError(t, err)
	assert.Len(t, f.kvk.searched, 1)
	f.kvk.err = lookups.ErrKVKUnavailable
	_, err = f.svc.SearchKVK(staffCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKUnavailable)
	_, err = f.svc.KVKProfile(staffCtx(), "12345678", "")
	assert.ErrorIs(t, err, lookups.ErrKVKUnavailable)
	assert.Len(t, f.website.searched, 2)
	assert.Len(t, f.website.profiles, 1)
}

func TestKVKWebsite_ErrorsPassThrough(t *testing.T) {
	f := setup(t)
	_, err := f.svc.SetKVKWebsite(adminCtx(), true)
	require.NoError(t, err)
	f.website.err = lookups.ErrKVKBlocked
	_, err = f.svc.SearchKVK(staffCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKBlocked)
	_, err = f.svc.SearchKVK(staffCtx(), "x")
	assert.ErrorIs(t, err, lookups.ErrKVKQueryInvalid)
	assert.Len(t, f.website.searched, 1, "an invalid query asks nobody")
}

func TestKVKWebsite_RateLimitedPerShopAndOverall(t *testing.T) {
	f := setup(t)
	f.svc.WithLimit(2, time.Minute)
	for _, ctx := range []context.Context{adminCtx(), tenant.WithRole(otherShopCtx(), tenant.RoleCustomerAdmin)} {
		_, err := f.svc.SetKVKWebsite(ctx, true)
		require.NoError(t, err)
	}
	// memStore keeps one shop's settings: both shops see the website on.
	_, err := f.svc.SearchKVK(staffCtx(), "Example")
	require.NoError(t, err)
	_, err = f.svc.SearchKVK(otherShopCtx(), "Example")
	require.NoError(t, err)
	_, err = f.svc.SearchKVK(otherShopCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKRateLimited, "all shops together count for the website")
	assert.ErrorIs(t, f.svc.CheckKVKWebsite(adminCtx()), lookups.ErrKVKRateLimited, "the check counts too")
	assert.Len(t, f.website.searched, 2)
}

func TestKVKWebsite_RateLimitedPerShop(t *testing.T) {
	f := setup(t)
	f.svc.WithLimit(3, time.Minute)
	_, err := f.svc.SetKVKWebsite(adminCtx(), true)
	require.NoError(t, err)
	for range 3 {
		_, err := f.svc.SearchKVK(staffCtx(), "Example")
		require.NoError(t, err)
	}
	_, err = f.svc.SearchKVK(staffCtx(), "Example")
	assert.ErrorIs(t, err, lookups.ErrKVKRateLimited)
}

func TestKVKWebsite_CheckWorksWhileOffWithANeutralWord(t *testing.T) {
	f := setup(t)
	require.NoError(t, f.svc.CheckKVKWebsite(adminCtx()))
	require.Len(t, f.website.searched, 1)
	assert.Equal(t, lookups.KVKQuery{Name: "bakkerij"}, f.website.searched[0])
	assert.Empty(t, f.outbox.Events, "a check records nothing")

	f.website.err = lookups.ErrKVKBlocked
	assert.ErrorIs(t, f.svc.CheckKVKWebsite(adminCtx()), lookups.ErrKVKBlocked)
}
