package iam

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ListDevicesUseCase lists the caller's own phones; with all, an owner or
// admin sees every phone of the shop (a plain user still sees their own).
type ListDevicesUseCase struct {
	db      *gorm.DB
	devices iamDomain.DeviceRepository
}

func NewListDevicesUseCase(db *gorm.DB, devices iamDomain.DeviceRepository) *ListDevicesUseCase {
	return &ListDevicesUseCase{db: db, devices: devices}
}

func (uc *ListDevicesUseCase) Execute(ctx context.Context, all bool) ([]iamDomain.Device, error) {
	userID := tenant.UserIDFromContext(ctx)
	if all && managesShopDevices(ctx) {
		userID = ""
	} else if userID == "" {
		return []iamDomain.Device{}, nil
	}
	var out []iamDomain.Device
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.devices.List(ctx, userID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listDevices: %w", err)
	}
	return out, nil
}
