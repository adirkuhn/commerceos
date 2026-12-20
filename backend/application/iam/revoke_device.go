package iam

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// RevokeDeviceUseCase signs a phone out for good. Its own user may revoke
// it whatever their role (the app's sign out does); an owner or admin may
// revoke any phone of the shop. Another user's phone is not found for a
// plain user. Revoking a revoked phone changes nothing.
type RevokeDeviceUseCase struct {
	db      *gorm.DB
	devices iamDomain.DeviceRepository
	outbox  eventrecord.Enqueuer
}

func NewRevokeDeviceUseCase(db *gorm.DB, devices iamDomain.DeviceRepository, outbox eventrecord.Enqueuer) *RevokeDeviceUseCase {
	return &RevokeDeviceUseCase{db: db, devices: devices, outbox: outbox}
}

func (uc *RevokeDeviceUseCase) Execute(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		d, err := uc.devices.FindByID(ctx, id)
		if err != nil {
			return err
		}
		if d.UserID != tenant.UserIDFromContext(ctx) && !managesShopDevices(ctx) {
			return iamDomain.ErrDeviceNotFound
		}
		return revokeDevice(ctx, uc.devices, uc.outbox, *d, time.Now(), "")
	})
	if err != nil {
		return fmt.Errorf("revokeDevice: %w", err)
	}
	return nil
}

// revokeDevice revokes d and records iam.device.revoked; a no-op when it
// is revoked already. reason, when set, says why the system revoked it.
func revokeDevice(ctx context.Context, devices iamDomain.DeviceRepository, outbox eventrecord.Enqueuer, d iamDomain.Device, now time.Time, reason string) error {
	if d.RevokedAt != nil {
		return nil
	}
	if err := devices.Revoke(ctx, d.ID, now); err != nil {
		return err
	}
	data := eventrecord.Data{"user_id": d.UserID, "name": d.Name}
	if reason != "" {
		data["reason"] = reason
	}
	return eventrecord.Record(ctx, outbox, events.DeviceRevoked, d.ID, data,
		eventrecord.NewChanges().Set("revoked_at", nil, now))
}

// managesShopDevices: owners and admins see and revoke every phone of the
// shop. It only widens what the caller reaches -- anyone may revoke their
// own phone -- so it is no role gate on the route (unlike
// tenant.IsTenantAdmin, which cmd/api's admin-check scan treats as one).
func managesShopDevices(ctx context.Context) bool {
	switch tenant.RoleFromContext(ctx) {
	case tenant.RoleSuperAdmin, tenant.RoleCustomerOwner, tenant.RoleCustomerAdmin:
		return true
	}
	return false
}
