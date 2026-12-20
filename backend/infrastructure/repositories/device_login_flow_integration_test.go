//go:build integration

package repositories_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"testing"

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
	session := appiam.NewStartDeviceSessionUseCase(db, devices, secret)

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
