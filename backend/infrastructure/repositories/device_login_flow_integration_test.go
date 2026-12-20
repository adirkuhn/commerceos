//go:build integration

package repositories_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The whole phone sign-in on the app role (RLS enforced): authorize as a
// signed-in user, trade the code once, start sessions, and lose them when
// the Users page revokes the user's phones. Another shop sees none of it.
func TestDeviceLogin_Integration_Flow(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	devices := repositories.NewDeviceRepo(db)
	auths := repositories.NewDeviceAuthorizationRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	secret := []byte("integration-secret")

	tenantID, _ := newTestTenant()
	otherTenant, _ := newTestTenant()
	userID := uuid.NewString()
	userCtx := tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerUser), userID)
	ownerCtx := tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerOwner), uuid.NewString())
	otherOwner := tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(context.Background(), otherTenant), tenant.RoleCustomerOwner), uuid.NewString())

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	authorize := appiam.NewCreateDeviceAuthorizationUseCase(db, auths, outbox)
	exchange := appiam.NewExchangeDeviceCodeUseCase(db, auths, devices, repositories.NewCompanyProfileRepo(db), secret, outbox)
	session := appiam.NewStartDeviceSessionUseCase(db, devices, secret, outbox)

	code, err := authorize.Execute(userCtx, appiam.CreateDeviceAuthorizationInput{CodeChallenge: challenge, DeviceName: "Pixel"})
	require.NoError(t, err)

	// A wrong verifier spends the code.
	_, err = exchange.Execute(context.Background(), code.Code, "wrong")
	require.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid)
	_, err = exchange.Execute(context.Background(), code.Code, verifier)
	require.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid)

	code, err = authorize.Execute(userCtx, appiam.CreateDeviceAuthorizationInput{CodeChallenge: challenge, DeviceName: "Pixel"})
	require.NoError(t, err)
	login, err := exchange.Execute(context.Background(), code.Code, verifier)
	require.NoError(t, err)
	assert.Equal(t, tenantID, login.TenantID)
	_, err = exchange.Execute(context.Background(), code.Code, verifier)
	require.ErrorIs(t, err, iamDomain.ErrDeviceCodeInvalid, "a code works once")

	_, err = session.Execute(context.Background(), login.DeviceToken)
	require.NoError(t, err)

	// Another shop's owner sees and revokes nothing.
	list := appiam.NewListDevicesUseCase(db, devices)
	theirs, err := list.Execute(otherOwner, true)
	require.NoError(t, err)
	assert.Empty(t, theirs)
	require.ErrorIs(t, appiam.NewRevokeDeviceUseCase(db, devices, outbox).Execute(otherOwner, login.DeviceID), iamDomain.ErrDeviceNotFound)
	n, err := appiam.NewRevokeUserDevicesUseCase(db, devices, outbox).Execute(otherOwner, userID)
	require.NoError(t, err)
	assert.Zero(t, n)

	mine, err := list.Execute(userCtx, false)
	require.NoError(t, err)
	require.Len(t, mine, 1)

	// The user's role changed (or they were blocked or removed): the
	// Users page revokes their phones and the session stops.
	n, err = appiam.NewRevokeUserDevicesUseCase(db, devices, outbox).Execute(ownerCtx, userID)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	_, err = session.Execute(context.Background(), login.DeviceToken)
	require.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)
}

// A super admin with their own shop connects a phone as that shop's
// owner: the row and every session say customer_owner of that tenant,
// never super_admin. The shop's owner sees the phone on the Phones list
// and revokes it; the next session is refused.
func TestDeviceLogin_Integration_SuperAdminConnectsAsTheShopsOwner(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	devices := repositories.NewDeviceRepo(db)
	auths := repositories.NewDeviceAuthorizationRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	secret := []byte("integration-secret")
	tenantID, _ := newTestTenant()
	adminID := uuid.NewString()
	superCtx := tenant.WithSuperAdmin(tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleSuperAdmin), adminID))
	ownerCtx := tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerOwner), uuid.NewString())

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	code, err := appiam.NewCreateDeviceAuthorizationUseCase(db, auths, outbox).
		Execute(superCtx, appiam.CreateDeviceAuthorizationInput{CodeChallenge: challenge, DeviceName: "Pixel"})
	require.NoError(t, err)
	login, err := appiam.NewExchangeDeviceCodeUseCase(db, auths, devices, repositories.NewCompanyProfileRepo(db), secret, outbox).
		Execute(context.Background(), code.Code, verifier)
	require.NoError(t, err)
	assert.Equal(t, "customer_owner", login.Role)
	assert.Equal(t, tenantID, login.TenantID)

	var row struct{ Role, TenantID string }
	require.NoError(t, superDB.Raw(`SELECT role, tenant_id::text AS tenant_id FROM iam_devices WHERE id = ?`, login.DeviceID).Scan(&row).Error)
	assert.Equal(t, "customer_owner", row.Role)
	assert.Equal(t, tenantID, row.TenantID)

	session := appiam.NewStartDeviceSessionUseCase(db, devices, secret, outbox)
	s, err := session.Execute(context.Background(), login.DeviceToken)
	require.NoError(t, err)
	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(s.AccessToken, claims, func(*jwt.Token) (any, error) { return secret, nil })
	require.NoError(t, err)
	assert.Equal(t, "customer_owner", claims["role"])
	assert.Equal(t, tenantID, claims["tenant_id"])
	assert.Equal(t, "device", claims["kind"])

	listed, err := appiam.NewListDevicesUseCase(db, devices).Execute(ownerCtx, true)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, login.DeviceID, listed[0].ID)

	require.NoError(t, appiam.NewRevokeDeviceUseCase(db, devices, outbox).Execute(ownerCtx, login.DeviceID))
	_, err = session.Execute(context.Background(), login.DeviceToken)
	require.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)

	var subjects []string
	require.NoError(t, superDB.Raw(`SELECT subject FROM outbox_messages WHERE payload->>'tenant_id' = ? ORDER BY id`, tenantID).Scan(&subjects).Error)
	assert.Equal(t, []string{"iam.device_authorization.created", "iam.device.authorized", "iam.device.revoked"}, subjects)
}

// A phone unused for longer than the limit is refused, and the revoke and
// its event are committed although the call is refused.
func TestDeviceLogin_Integration_AnExpiredDeviceIsRevoked(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	devices := repositories.NewDeviceRepo(db)
	auths := repositories.NewDeviceAuthorizationRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	secret := []byte("integration-secret")
	tenantID, _ := newTestTenant()
	userCtx := tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerUser), uuid.NewString())

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	sum := sha256.Sum256([]byte(verifier))
	code, err := appiam.NewCreateDeviceAuthorizationUseCase(db, auths, outbox).
		Execute(userCtx, appiam.CreateDeviceAuthorizationInput{CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]), DeviceName: "Pixel"})
	require.NoError(t, err)
	login, err := appiam.NewExchangeDeviceCodeUseCase(db, auths, devices, repositories.NewCompanyProfileRepo(db), secret, outbox).
		Execute(context.Background(), code.Code, verifier)
	require.NoError(t, err)

	old := time.Now().Add(-iamDomain.DeviceUnusedLimit - time.Hour)
	require.NoError(t, superDB.Exec(`UPDATE iam_devices SET created_at = ?, last_seen_at = ? WHERE id = ?`, old, old, login.DeviceID).Error)

	_, err = appiam.NewStartDeviceSessionUseCase(db, devices, secret, outbox).Execute(context.Background(), login.DeviceToken)
	require.ErrorIs(t, err, iamDomain.ErrDeviceRevoked)

	var revoked int64
	require.NoError(t, superDB.Raw(`SELECT count(*) FROM iam_devices WHERE id = ? AND revoked_at IS NOT NULL`, login.DeviceID).Scan(&revoked).Error)
	assert.EqualValues(t, 1, revoked, "the revoke is committed")
	var reason string
	require.NoError(t, superDB.Raw(`SELECT payload->'data'->>'reason' FROM outbox_messages WHERE subject = 'iam.device.revoked' AND payload->>'entity_id' = ?`, login.DeviceID).Scan(&reason).Error)
	assert.Equal(t, "inactive", reason)
}
