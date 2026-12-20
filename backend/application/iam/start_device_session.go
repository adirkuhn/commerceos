//events:none a session only reads the device; last_seen_at is not a business change
package iam

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// deviceSessionTTL: a phone's access token lasts an hour; the app gets a
// new one with its device token.
const deviceSessionTTL = time.Hour

// DeviceSession is a short access token for the app.
type DeviceSession struct {
	AccessToken string
	ExpiresAt   time.Time
}

func mintDeviceSession(d iamDomain.Device, jwtSecret []byte) (DeviceSession, error) {
	exp := time.Now().Add(deviceSessionTTL)
	tok, err := mintToken(d.UserID, d.TenantID, d.Role, jwtSecret, exp)
	if err != nil {
		return DeviceSession{}, err
	}
	return DeviceSession{AccessToken: tok, ExpiresAt: exp}, nil
}

// StartDeviceSessionUseCase is the public session call: the app trades
// its device token for an access token, carrying the role the phone was
// connected with. An unknown token or a revoked device is refused with
// ErrDeviceRevoked; a role change, block or removal on the Users page
// revokes the user's devices (RevokeUserDevicesUseCase).
type StartDeviceSessionUseCase struct {
	db        *gorm.DB
	devices   iamDomain.DeviceRepository
	jwtSecret []byte
}

func NewStartDeviceSessionUseCase(db *gorm.DB, devices iamDomain.DeviceRepository, jwtSecret []byte) *StartDeviceSessionUseCase {
	return &StartDeviceSessionUseCase{db: db, devices: devices, jwtSecret: jwtSecret}
}

func (uc *StartDeviceSessionUseCase) Execute(ctx context.Context, deviceToken string) (*DeviceSession, error) {
	if deviceToken == "" {
		return nil, iamDomain.ErrDeviceRevoked
	}
	now := time.Now()
	var device *iamDomain.Device
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), uc.db, func(ctx context.Context) error {
		d, err := uc.devices.FindByTokenHashForUpdate(ctx, hashDeviceSecret(deviceToken))
		if err != nil {
			return err
		}
		if d == nil || d.RevokedAt != nil || !iamDomain.DeviceRoleAllowed(d.Role) {
			return iamDomain.ErrDeviceRevoked
		}
		device = d
		if !d.SeenDue(now) {
			return nil
		}
		return uc.devices.TouchSession(ctx, d.ID, now)
	})
	if err != nil {
		return nil, fmt.Errorf("startDeviceSession: %w", err)
	}
	s, err := mintDeviceSession(*device, uc.jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("startDeviceSession: %w", err)
	}
	return &s, nil
}
