package iam

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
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
	tok, err := mintToken(d.UserID, d.TenantID, d.Role, tenant.TokenKindDevice, jwtSecret, exp)
	if err != nil {
		return DeviceSession{}, err
	}
	return DeviceSession{AccessToken: tok, ExpiresAt: exp}, nil
}

// StartDeviceSessionUseCase is the public session call: the app trades
// its device token for an access token, carrying the role the phone was
// connected with. An unknown token or a revoked device is refused with
// ErrDeviceRevoked; a role change, block or removal on the Users page
// revokes the user's devices (RevokeUserDevicesUseCase). A device unused
// for longer than iamDomain.DeviceUnusedLimit is revoked (event, reason
// inactive) and refused the same way. Recording last_seen_at is no
// business change and raises no event.
type StartDeviceSessionUseCase struct {
	db        *gorm.DB
	devices   iamDomain.DeviceRepository
	jwtSecret []byte
	outbox    eventrecord.Enqueuer
}

func NewStartDeviceSessionUseCase(db *gorm.DB, devices iamDomain.DeviceRepository, jwtSecret []byte, outbox eventrecord.Enqueuer) *StartDeviceSessionUseCase {
	return &StartDeviceSessionUseCase{db: db, devices: devices, jwtSecret: jwtSecret, outbox: outbox}
}

func (uc *StartDeviceSessionUseCase) Execute(ctx context.Context, deviceToken string) (*DeviceSession, error) {
	if deviceToken == "" {
		return nil, iamDomain.ErrDeviceRevoked
	}
	now := time.Now()
	var device *iamDomain.Device
	// expired is decided inside the transaction but returned after it
	// commits, so the revoke is kept although the call is refused.
	expired := false
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), uc.db, func(ctx context.Context) error {
		d, err := uc.devices.FindByTokenHashForUpdate(ctx, hashDeviceSecret(deviceToken))
		if err != nil {
			return err
		}
		if d == nil || d.RevokedAt != nil || !iamDomain.DeviceRoleAllowed(d.Role) {
			return iamDomain.ErrDeviceRevoked
		}
		if d.Expired(now) {
			expired = true
			// Recorded in the device's shop, by the system.
			return revokeDevice(tenant.WithTenantID(ctx, d.TenantID), uc.devices, uc.outbox, *d, now, iamDomain.DeviceExpiredInactive)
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
	if expired {
		return nil, fmt.Errorf("startDeviceSession: %w", iamDomain.ErrDeviceRevoked)
	}
	s, err := mintDeviceSession(*device, uc.jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("startDeviceSession: %w", err)
	}
	return &s, nil
}
