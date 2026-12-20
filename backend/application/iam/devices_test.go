package iam_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ── fakes ─────────────────────────────────────────────────────────────────────

// newTxDB accepts any number of tenant.WithTenant transactions.
func newTxDB(t *testing.T) *gorm.DB {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for range 8 {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	return gormDB
}

type fakeDevices struct{ rows map[string]*iamDomain.Device }

func newFakeDevices(ds ...iamDomain.Device) *fakeDevices {
	f := &fakeDevices{rows: map[string]*iamDomain.Device{}}
	for i := range ds {
		d := ds[i]
		f.rows[d.ID] = &d
	}
	return f
}

// visible mimics RLS: a tenant sees only its own rows.
func visible(ctx context.Context, d *iamDomain.Device) bool {
	return tenant.IsSuperAdmin(ctx) || d.TenantID == tenant.IDFromContext(ctx)
}

func (f *fakeDevices) Create(_ context.Context, d *iamDomain.Device) error {
	d.ID = "device-new"
	cp := *d
	f.rows[d.ID] = &cp
	return nil
}
func (f *fakeDevices) FindByTokenHashForUpdate(ctx context.Context, h string) (*iamDomain.Device, error) {
	for _, d := range f.rows {
		if d.TokenHash == h && visible(ctx, d) {
			cp := *d
			return &cp, nil
		}
	}
	return nil, nil
}
func (f *fakeDevices) FindByID(ctx context.Context, id string) (*iamDomain.Device, error) {
	d, ok := f.rows[id]
	if !ok || !visible(ctx, d) {
		return nil, iamDomain.ErrDeviceNotFound
	}
	cp := *d
	return &cp, nil
}
func (f *fakeDevices) List(ctx context.Context, userID string) ([]iamDomain.Device, error) {
	var out []iamDomain.Device
	for _, d := range f.rows {
		if visible(ctx, d) && (userID == "" || d.UserID == userID) {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (f *fakeDevices) ListActiveByUser(ctx context.Context, userID string) ([]iamDomain.Device, error) {
	var out []iamDomain.Device
	for _, d := range f.rows {
		if visible(ctx, d) && d.UserID == userID && d.RevokedAt == nil {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (f *fakeDevices) Revoke(_ context.Context, id string, at time.Time) error {
	f.rows[id].RevokedAt = &at
	return nil
}
func (f *fakeDevices) TouchSession(_ context.Context, id string, at time.Time) error {
	f.rows[id].LastSeenAt = &at
	return nil
}

type fakeAuthorizations struct {
	rows          map[string]*iamDomain.DeviceAuthorization
	deleteExpired []string
}

func (f *fakeAuthorizations) Create(_ context.Context, a *iamDomain.DeviceAuthorization) error {
	if f.rows == nil {
		f.rows = map[string]*iamDomain.DeviceAuthorization{}
	}
	a.ID = "auth-1"
	cp := *a
	f.rows[a.ID] = &cp
	return nil
}
func (f *fakeAuthorizations) DeleteExpired(_ context.Context, userID string, _ time.Time) error {
	f.deleteExpired = append(f.deleteExpired, userID)
	return nil
}
func (f *fakeAuthorizations) FindByCodeHashForUpdate(_ context.Context, h string) (*iamDomain.DeviceAuthorization, error) {
	for _, a := range f.rows {
		if a.CodeHash == h {
			cp := *a
			return &cp, nil
		}
	}
	return nil, nil
}
func (f *fakeAuthorizations) MarkUsed(_ context.Context, id string, at time.Time) error {
	f.rows[id].UsedAt = &at
	return nil
}

type fakeCompany struct{ name string }

func (f fakeCompany) Get(context.Context) (*settingsDomain.CompanyProfile, error) {
	return &settingsDomain.CompanyProfile{LegalName: f.name}, nil
}

func userCtx(tenantID, userID string, role tenant.Role) context.Context {
	return tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), role), userID)
}

func challengeFor(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

var deviceSecret = []byte("test-secret")

// verifier is RFC 7636's appendix B example (43 characters, base64url
// without padding); its challenge is rfcChallenge.
const (
	verifier     = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	rfcChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func parse(t *testing.T, token string) *parsedClaims {
	t.Helper()
	c := &parsedClaims{}
	_, err := jwt.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return deviceSecret, nil })
	require.NoError(t, err)
	return c
}

// authorize runs CreateDeviceAuthorization as a signed-in user and returns
// the code.
func authorize(t *testing.T, auths *fakeAuthorizations, role tenant.Role) string {
	t.Helper()
	uc := appiam.NewCreateDeviceAuthorizationUseCase(newTxDB(t), auths, &eventrecordtest.Outbox{})
	got, err := uc.Execute(userCtx("tenant-1", "user-1", role), appiam.CreateDeviceAuthorizationInput{
		CodeChallenge: rfcChallenge, DeviceName: "Pixel 8",
	})
	require.NoError(t, err)
	return got.Code
}

func exchanger(t *testing.T, auths *fakeAuthorizations, devices *fakeDevices, outbox *eventrecordtest.Outbox) *appiam.ExchangeDeviceCodeUseCase {
	return appiam.NewExchangeDeviceCodeUseCase(newTxDB(t), auths, devices, fakeCompany{name: "Test Shop"}, deviceSecret, outbox)
}

// ── authorization ────────────────────────────────────────────────────────────

func TestCreateDeviceAuthorization_storesOnlyTheHashAndRecordsAnEvent(t *testing.T) {
	auths := &fakeAuthorizations{}
	outbox := &eventrecordtest.Outbox{}
	uc := appiam.NewCreateDeviceAuthorizationUseCase(newTxDB(t), auths, outbox)

	got, err := uc.Execute(userCtx("tenant-1", "user-1", tenant.RoleCustomerUser), appiam.CreateDeviceAuthorizationInput{
		CodeChallenge: challengeFor(verifier), DeviceName: "  Pixel 8 ",
	})

	require.NoError(t, err)
	require.Len(t, got.Code, 43)
	assert.WithinDuration(t, time.Now().Add(5*time.Minute), got.ExpiresAt, 5*time.Second)
	stored := auths.rows["auth-1"]
	assert.Equal(t, sha(got.Code), stored.CodeHash)
	assert.NotContains(t, stored.CodeHash, got.Code)
	assert.Equal(t, "Pixel 8", stored.DeviceName)
	assert.Equal(t, "customer_user", stored.Role)
	assert.Equal(t, []string{"user-1"}, auths.deleteExpired)
	e := onlyEvent(t, outbox)
	assert.Equal(t, "iam.device_authorization.created", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), got.Code)
}

func TestCreateDeviceAuthorization_refusesBadInput(t *testing.T) {
	cases := map[string]struct {
		ctx       context.Context
		challenge string
		name      string
		want      error
	}{
		"short challenge":            {userCtx("t", "u", tenant.RoleCustomerOwner), "abc", "Pixel", iamDomain.ErrDeviceChallengeInvalid},
		"empty name":                 {userCtx("t", "u", tenant.RoleCustomerOwner), challengeFor(verifier), "  ", iamDomain.ErrDeviceNameInvalid},
		"super admin without a shop": {userCtx("", "u", tenant.RoleSuperAdmin), challengeFor(verifier), "Pixel", iamDomain.ErrDeviceShopRequired},
		"no tenant":                  {userCtx("", "u", tenant.RoleCustomerOwner), challengeFor(verifier), "Pixel", iamDomain.ErrDeviceShopRequired},
		"no user":                    {userCtx("t", "", tenant.RoleCustomerOwner), challengeFor(verifier), "Pixel", iamDomain.ErrDeviceRoleNotAllowed},
		"unknown role":               {userCtx("t", "u", tenant.Role("root")), challengeFor(verifier), "Pixel", iamDomain.ErrDeviceRoleNotAllowed},
		"scanner token":              {tenant.WithTokenKind(userCtx("t", "u", tenant.RoleCustomerOwner), tenant.TokenKindScanner), challengeFor(verifier), "Pixel", iamDomain.ErrDeviceSignInRequired},
		"phone session token":        {tenant.WithTokenKind(userCtx("t", "u", tenant.RoleCustomerOwner), tenant.TokenKindDevice), challengeFor(verifier), "Pixel", iamDomain.ErrDeviceSignInRequired},
		"unknown token kind":         {tenant.WithTokenKind(userCtx("t", "u", tenant.RoleSuperAdmin), "foo"), challengeFor(verifier), "Pixel", iamDomain.ErrDeviceSignInRequired},
		"too long name":              {userCtx("t", "u", tenant.RoleCustomerOwner), challengeFor(verifier), string(make([]byte, 101)), iamDomain.ErrDeviceNameInvalid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			uc := appiam.NewCreateDeviceAuthorizationUseCase(newTxDB(t), &fakeAuthorizations{}, &eventrecordtest.Outbox{})
			_, err := uc.Execute(tc.ctx, appiam.CreateDeviceAuthorizationInput{CodeChallenge: tc.challenge, DeviceName: tc.name})
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestExchangeDeviceCode_acceptsTheRFC7636ExampleVerifier(t *testing.T) {
	require.Equal(t, rfcChallenge, challengeFor(verifier), "the test's own S256 matches RFC 7636 appendix B")
	auths := &fakeAuthorizations{}
	code := authorize(t, auths, tenant.RoleCustomerUser)
	_, err := exchanger(t, auths, newFakeDevices(), &eventrecordtest.Outbox{}).Execute(context.Background(), code, verifier)
	require.NoError(t, err)
}

// A super admin with their own shop connects a phone as that shop's
// owner: the device row and every session carry customer_owner of the
// token's tenant, never super_admin (so never bypass_rls).
func TestSuperAdmin_connectsAPhoneAsTheShopsOwner(t *testing.T) {
	auths := &fakeAuthorizations{}
	devices := newFakeDevices()
	outbox := &eventrecordtest.Outbox{}
	code := authorize(t, auths, tenant.RoleSuperAdmin)
	assert.Equal(t, "customer_owner", auths.rows["auth-1"].Role)

	login, err := exchanger(t, auths, devices, outbox).Execute(context.Background(), code, verifier)

	require.NoError(t, err)
	d := devices.rows["device-new"]
	assert.Equal(t, "customer_owner", d.Role)
	assert.Equal(t, "tenant-1", d.TenantID)
	assert.Equal(t, "customer_owner", login.Role)
	c := parse(t, login.Session.AccessToken)
	assert.Equal(t, "customer_owner", c.Role)
	assert.Equal(t, "tenant-1", c.TenantID)

	s, err := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{}).Execute(context.Background(), login.DeviceToken)
	require.NoError(t, err)
	c = parse(t, s.AccessToken)
	assert.Equal(t, "customer_owner", c.Role)
	assert.Equal(t, "tenant-1", c.TenantID)
	assert.Equal(t, "device", c.Kind)
}

// An lm2 sign-in without a kind claim may authorize, whatever the role.
func TestCreateDeviceAuthorization_aPersonalSignInWithoutKindPasses(t *testing.T) {
	noKind := userCtx("t", "u", tenant.RoleCustomerUser)
	for _, ctx := range []context.Context{noKind, tenant.WithTokenKind(noKind, "")} {
		uc := appiam.NewCreateDeviceAuthorizationUseCase(newTxDB(t), &fakeAuthorizations{}, &eventrecordtest.Outbox{})
		_, err := uc.Execute(ctx, appiam.CreateDeviceAuthorizationInput{CodeChallenge: rfcChallenge, DeviceName: "Pixel"})
		require.NoError(t, err)
	}
}

// ── token exchange ───────────────────────────────────────────────────────────

func TestExchangeDeviceCode_createsTheDeviceAndMintsASession(t *testing.T) {
	auths := &fakeAuthorizations{}
	devices := newFakeDevices()
	outbox := &eventrecordtest.Outbox{}
	code := authorize(t, auths, tenant.RoleCustomerAdmin)

	login, err := exchanger(t, auths, devices, outbox).Execute(context.Background(), code, verifier)

	require.NoError(t, err)
	assert.Equal(t, "device-new", login.DeviceID)
	assert.Len(t, login.DeviceToken, 43)
	d := devices.rows["device-new"]
	assert.Equal(t, sha(login.DeviceToken), d.TokenHash)
	assert.Equal(t, "Pixel 8", d.Name)
	assert.Equal(t, "tenant-1", d.TenantID)
	assert.Equal(t, "Test Shop", login.TenantName)
	c := parse(t, login.Session.AccessToken)
	assert.Equal(t, "user-1", c.UserID)
	assert.Equal(t, "tenant-1", c.TenantID)
	assert.Equal(t, "customer_admin", c.Role)
	assert.WithinDuration(t, time.Now().Add(time.Hour), login.Session.ExpiresAt, 5*time.Second)
	e := onlyEvent(t, outbox)
	assert.Equal(t, "iam.device.authorized", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), login.DeviceToken)
}

func TestExchangeDeviceCode_aCodeWorksOnlyOnce(t *testing.T) {
	auths := &fakeAuthorizations{}
	devices := newFakeDevices()
	code := authorize(t, auths, tenant.RoleCustomerUser)
	uc := exchanger(t, auths, devices, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), code, verifier)
	require.NoError(t, err)
	_, err = uc.Execute(context.Background(), code, verifier)

	assert.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid)
	assert.Len(t, devices.rows, 1)
}

func TestExchangeDeviceCode_refusesAnExpiredCode(t *testing.T) {
	auths := &fakeAuthorizations{}
	code := authorize(t, auths, tenant.RoleCustomerUser)
	auths.rows["auth-1"].ExpiresAt = time.Now().Add(-time.Second)
	devices := newFakeDevices()

	_, err := exchanger(t, auths, devices, &eventrecordtest.Outbox{}).Execute(context.Background(), code, verifier)

	assert.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid)
	assert.Empty(t, devices.rows)
}

func TestExchangeDeviceCode_aWrongVerifierIsRefusedAndSpendsTheCode(t *testing.T) {
	auths := &fakeAuthorizations{}
	code := authorize(t, auths, tenant.RoleCustomerUser)
	devices := newFakeDevices()
	uc := exchanger(t, auths, devices, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), code, "not-the-verifier")
	assert.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid)
	assert.NotNil(t, auths.rows["auth-1"].UsedAt, "a wrong verifier spends the code")

	_, err = uc.Execute(context.Background(), code, verifier)
	assert.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid)
	assert.Empty(t, devices.rows)
}

func TestExchangeDeviceCode_refusesAnUnknownCode(t *testing.T) {
	_, err := exchanger(t, &fakeAuthorizations{}, newFakeDevices(), &eventrecordtest.Outbox{}).
		Execute(context.Background(), "nope", verifier)
	assert.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid)
}

// ── session ──────────────────────────────────────────────────────────────────

func device(id, tenantID, userID, role, token string) iamDomain.Device {
	return iamDomain.Device{ID: id, TenantID: tenantID, UserID: userID, Name: "Phone " + id, Role: role, TokenHash: sha(token), CreatedAt: time.Now()}
}

func TestStartDeviceSession_mintsAnHourWithTheDevicesRoleAndRecordsLastSeen(t *testing.T) {
	devices := newFakeDevices(device("d1", "tenant-1", "user-1", "customer_user", "tok"))
	uc := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), "tok")

	require.NoError(t, err)
	c := parse(t, s.AccessToken)
	assert.Equal(t, "user-1", c.UserID)
	assert.Equal(t, "tenant-1", c.TenantID)
	assert.Equal(t, "customer_user", c.Role)
	assert.Equal(t, "device", c.Kind, "a phone session says what it is")
	assert.WithinDuration(t, time.Now().Add(time.Hour), s.ExpiresAt, 5*time.Second)
	require.NotNil(t, devices.rows["d1"].LastSeenAt)
}

func TestStartDeviceSession_neverRaisesTheRoleAboveTheAuthorizingSignIn(t *testing.T) {
	// The device was connected by a customer_user. Whatever happened to
	// the user since, the session carries no more than that.
	devices := newFakeDevices(device("d1", "tenant-1", "user-1", "customer_user", "tok"))
	uc := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{})

	s, err := uc.Execute(context.Background(), "tok")

	require.NoError(t, err)
	assert.Equal(t, "customer_user", parse(t, s.AccessToken).Role)
}

// Every shop role keeps exactly its role; none is raised.
func TestStartDeviceSession_eachShopRoleKeepsItsRole(t *testing.T) {
	for _, r := range []string{"customer_user", "customer_admin", "customer_owner"} {
		devices := newFakeDevices(device("d1", "tenant-1", "user-1", r, "tok"))
		s, err := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{}).Execute(context.Background(), "tok")
		require.NoError(t, err)
		assert.Equal(t, r, parse(t, s.AccessToken).Role)
	}
}

// A row with super_admin (none is ever made) fails closed.
func TestStartDeviceSession_aSuperAdminRowIsRefused(t *testing.T) {
	devices := newFakeDevices(device("d1", "tenant-1", "user-1", "super_admin", "tok"))
	_, err := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{}).Execute(context.Background(), "tok")
	assert.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)
}

// A phone unused for longer than the limit is refused and revoked, with
// the event; last_seen_at is not moved first.
func TestStartDeviceSession_anExpiredDeviceIsRefusedAndRevoked(t *testing.T) {
	old := time.Now().Add(-iamDomain.DeviceUnusedLimit - time.Minute)
	d := device("d1", "tenant-1", "user-1", "customer_owner", "tok")
	d.CreatedAt, d.LastSeenAt = old, &old
	devices := newFakeDevices(d)
	outbox := &eventrecordtest.Outbox{}

	_, err := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, outbox).Execute(context.Background(), "tok")

	assert.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)
	require.NotNil(t, devices.rows["d1"].RevokedAt)
	assert.Equal(t, old, *devices.rows["d1"].LastSeenAt, "expiry is checked before last_seen_at moves")
	e := onlyEvent(t, outbox)
	assert.Equal(t, "iam.device.revoked", e.Subject)
	assert.Contains(t, fmt.Sprint(e.Payload), "inactive")
}

func TestStartDeviceSession_aDeviceInsideTheLimitGetsASession(t *testing.T) {
	recent := time.Now().Add(-iamDomain.DeviceUnusedLimit + time.Hour)
	d := device("d1", "tenant-1", "user-1", "customer_owner", "tok")
	d.CreatedAt, d.LastSeenAt = recent, &recent
	devices := newFakeDevices(d)

	_, err := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{}).Execute(context.Background(), "tok")

	require.NoError(t, err)
	assert.Nil(t, devices.rows["d1"].RevokedAt)
}

func TestStartDeviceSession_movesLastSeenAtMostHourly(t *testing.T) {
	recent := time.Now().Add(-10 * time.Minute)
	d := device("d1", "tenant-1", "user-1", "customer_user", "tok")
	d.LastSeenAt = &recent
	devices := newFakeDevices(d)

	_, err := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{}).Execute(context.Background(), "tok")

	require.NoError(t, err)
	assert.Equal(t, recent, *devices.rows["d1"].LastSeenAt)
}

func TestStartDeviceSession_aRevokedDeviceIsRefused(t *testing.T) {
	at := time.Now()
	d := device("d1", "tenant-1", "user-1", "customer_owner", "tok")
	d.RevokedAt = &at
	uc := appiam.NewStartDeviceSessionUseCase(newTxDB(t), newFakeDevices(d), deviceSecret, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), "tok")

	assert.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)
}

func TestStartDeviceSession_anUnknownTokenIsRefused(t *testing.T) {
	uc := appiam.NewStartDeviceSessionUseCase(newTxDB(t), newFakeDevices(), deviceSecret, &eventrecordtest.Outbox{})
	_, err := uc.Execute(context.Background(), "nope")
	assert.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)
}

// A user whose role changed, or who was blocked or removed, loses every
// phone (the Users page revokes them): the next session is refused, and a
// new sign-in carries the new role.
func TestRevokeUserDevices_thenTheSessionIsRefused(t *testing.T) {
	devices := newFakeDevices(
		device("d1", "tenant-1", "user-1", "customer_owner", "tok1"),
		device("d2", "tenant-1", "user-1", "customer_owner", "tok2"),
		device("d3", "tenant-1", "user-2", "customer_owner", "tok3"),
	)
	outbox := &eventrecordtest.Outbox{}
	revoke := appiam.NewRevokeUserDevicesUseCase(newTxDB(t), devices, outbox)

	n, err := revoke.Execute(userCtx("tenant-1", "owner-1", tenant.RoleCustomerOwner), "user-1")

	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Len(t, outbox.Events, 2)
	session := appiam.NewStartDeviceSessionUseCase(newTxDB(t), devices, deviceSecret, &eventrecordtest.Outbox{})
	for _, tok := range []string{"tok1", "tok2"} {
		_, err := session.Execute(context.Background(), tok)
		assert.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)
	}
	_, err = session.Execute(context.Background(), "tok3")
	assert.NoError(t, err, "another user's phone stays signed in")
}

func TestRevokeUserDevices_onlyOwnersAndAdmins(t *testing.T) {
	devices := newFakeDevices(device("d1", "tenant-1", "user-1", "customer_owner", "tok1"))
	_, err := appiam.NewRevokeUserDevicesUseCase(newTxDB(t), devices, &eventrecordtest.Outbox{}).
		Execute(userCtx("tenant-1", "user-2", tenant.RoleCustomerUser), "user-1")
	assert.ErrorIs(t, err, iamDomain.ErrDeviceNotFound)
	assert.Nil(t, devices.rows["d1"].RevokedAt)
}

// ── list and revoke ──────────────────────────────────────────────────────────

func TestListDevices_aUserSeesOwnAdminsSeeAllOnlyInTheirTenant(t *testing.T) {
	devices := newFakeDevices(
		device("d1", "tenant-1", "user-1", "customer_user", "a"),
		device("d2", "tenant-1", "user-2", "customer_user", "b"),
		device("d3", "tenant-2", "user-1", "customer_user", "c"),
	)
	uc := appiam.NewListDevicesUseCase(newTxDB(t), devices)

	mine, err := uc.Execute(userCtx("tenant-1", "user-1", tenant.RoleCustomerUser), true)
	require.NoError(t, err)
	assert.Equal(t, []string{"d1"}, ids(mine), "all=true is ignored for a plain user")

	all, err := uc.Execute(userCtx("tenant-1", "admin", tenant.RoleCustomerAdmin), true)
	require.NoError(t, err)
	assert.Equal(t, []string{"d1", "d2"}, ids(all))

	own, err := uc.Execute(userCtx("tenant-1", "user-2", tenant.RoleCustomerOwner), false)
	require.NoError(t, err)
	assert.Equal(t, []string{"d2"}, ids(own))
}

func ids(ds []iamDomain.Device) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.ID
	}
	return out
}

func TestRevokeDevice_ownDeviceRecordsTheChange(t *testing.T) {
	devices := newFakeDevices(device("d1", "tenant-1", "user-1", "customer_user", "a"))
	outbox := &eventrecordtest.Outbox{}

	err := appiam.NewRevokeDeviceUseCase(newTxDB(t), devices, outbox).
		Execute(userCtx("tenant-1", "user-1", tenant.RoleCustomerUser), "d1")

	require.NoError(t, err)
	require.NotNil(t, devices.rows["d1"].RevokedAt)
	e := onlyEvent(t, outbox)
	assert.Equal(t, "iam.device.revoked", e.Subject)
	ch := e.Changes()["revoked_at"]
	assert.Nil(t, ch[0])
	assert.NotNil(t, ch[1])
}

func TestRevokeDevice_anotherUsersDeviceIsNotFoundForAPlainUser(t *testing.T) {
	devices := newFakeDevices(device("d1", "tenant-1", "user-2", "customer_user", "a"))
	err := appiam.NewRevokeDeviceUseCase(newTxDB(t), devices, &eventrecordtest.Outbox{}).
		Execute(userCtx("tenant-1", "user-1", tenant.RoleCustomerUser), "d1")
	assert.ErrorIs(t, err, iamDomain.ErrDeviceNotFound)
	assert.Nil(t, devices.rows["d1"].RevokedAt)
}

func TestRevokeDevice_anAdminRevokesAnyInTheTenantButNotOtherTenants(t *testing.T) {
	devices := newFakeDevices(
		device("d1", "tenant-1", "user-2", "customer_user", "a"),
		device("d2", "tenant-2", "user-3", "customer_user", "b"),
	)
	uc := appiam.NewRevokeDeviceUseCase(newTxDB(t), devices, &eventrecordtest.Outbox{})
	admin := userCtx("tenant-1", "admin", tenant.RoleCustomerOwner)

	require.NoError(t, uc.Execute(admin, "d1"))
	assert.ErrorIs(t, uc.Execute(admin, "d2"), iamDomain.ErrDeviceNotFound)
	assert.Nil(t, devices.rows["d2"].RevokedAt)
}

func TestRevokeDevice_alreadyRevokedIsANoOp(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	d := device("d1", "tenant-1", "user-1", "customer_user", "a")
	d.RevokedAt = &at
	devices := newFakeDevices(d)
	outbox := &eventrecordtest.Outbox{}

	require.NoError(t, appiam.NewRevokeDeviceUseCase(newTxDB(t), devices, outbox).
		Execute(userCtx("tenant-1", "user-1", tenant.RoleCustomerUser), "d1"))
	assert.Equal(t, at, *devices.rows["d1"].RevokedAt)
	assert.Empty(t, outbox.Events)
}
