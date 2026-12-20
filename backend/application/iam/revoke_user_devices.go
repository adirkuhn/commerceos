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

// RevokeUserDevicesUseCase signs all of a user's phones out. Users and
// their roles live in lm2: the Users page calls this once lm2 confirmed a
// role change, a block or a removal, so a phone never keeps a role or a
// membership the user lost. Owners and admins only.
type RevokeUserDevicesUseCase struct {
	db      *gorm.DB
	devices iamDomain.DeviceRepository
	outbox  eventrecord.Enqueuer
}

func NewRevokeUserDevicesUseCase(db *gorm.DB, devices iamDomain.DeviceRepository, outbox eventrecord.Enqueuer) *RevokeUserDevicesUseCase {
	return &RevokeUserDevicesUseCase{db: db, devices: devices, outbox: outbox}
}

// Execute returns how many phones it revoked.
func (uc *RevokeUserDevicesUseCase) Execute(ctx context.Context, userID string) (int, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return 0, iamDomain.ErrDeviceNotFound
	}
	n := 0
	now := time.Now()
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		ds, err := uc.devices.ListActiveByUser(ctx, userID)
		if err != nil {
			return err
		}
		for _, d := range ds {
			if err := revokeDevice(ctx, uc.devices, uc.outbox, d, now, ""); err != nil {
				return err
			}
		}
		n = len(ds)
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("revokeUserDevices: %w", err)
	}
	return n, nil
}
