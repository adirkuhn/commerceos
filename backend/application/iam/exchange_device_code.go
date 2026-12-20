package iam

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// CompanyProfileReader reads the shop's company profile (its name).
type CompanyProfileReader interface {
	Get(ctx context.Context) (*settingsDomain.CompanyProfile, error)
}

// DeviceLogin is what the app gets for its one-time code: a device token
// shown once, and a first session.
type DeviceLogin struct {
	DeviceID    string
	DeviceToken string
	Session     DeviceSession
	UserID      string
	Role        string
	TenantID    string
	TenantName  string
}

// ExchangeDeviceCodeUseCase is the public token exchange: the app sends
// the one-time code and the verifier of its challenge. A code works once:
// the first try spends it, right or wrong. The caller has no identity
// yet, so the code is looked up across tenants (bypass_rls), like a
// scanner's pairing claim.
type ExchangeDeviceCodeUseCase struct {
	db        *gorm.DB
	auths     iamDomain.DeviceAuthorizationRepository
	devices   iamDomain.DeviceRepository
	company   CompanyProfileReader
	jwtSecret []byte
	outbox    eventrecord.Enqueuer
}

func NewExchangeDeviceCodeUseCase(db *gorm.DB, auths iamDomain.DeviceAuthorizationRepository, devices iamDomain.DeviceRepository, company CompanyProfileReader, jwtSecret []byte, outbox eventrecord.Enqueuer) *ExchangeDeviceCodeUseCase {
	return &ExchangeDeviceCodeUseCase{db: db, auths: auths, devices: devices, company: company, jwtSecret: jwtSecret, outbox: outbox}
}

func (uc *ExchangeDeviceCodeUseCase) Execute(ctx context.Context, code, verifier string) (*DeviceLogin, error) {
	token, err := newDeviceSecret()
	if err != nil {
		return nil, fmt.Errorf("exchangeDeviceCode: %w", err)
	}
	now := time.Now()
	var device *iamDomain.Device
	// refused is decided inside the transaction but returned after it
	// commits, so a wrong verifier still spends the code.
	refused := false
	err = tenant.WithTenant(tenant.WithSuperAdmin(ctx), uc.db, func(ctx context.Context) error {
		a, err := uc.auths.FindByCodeHashForUpdate(ctx, hashDeviceSecret(code))
		if err != nil {
			return err
		}
		if a == nil || a.UsedAt != nil || !now.Before(a.ExpiresAt) {
			refused = true
			return nil
		}
		if err := uc.auths.MarkUsed(ctx, a.ID, now); err != nil {
			return err
		}
		if !verifierMatches(verifier, a.CodeChallenge) {
			refused = true
			return nil
		}
		device = &iamDomain.Device{
			TenantID: a.TenantID, UserID: a.UserID, Name: a.DeviceName, Role: a.Role,
			TokenHash: hashDeviceSecret(token), CreatedAt: now, LastSeenAt: &now,
		}
		if err := uc.devices.Create(ctx, device); err != nil {
			return err
		}
		// The phone calls unauthenticated: it acts as the user who
		// connected it, in their shop.
		actorCtx := tenant.WithUserID(tenant.WithRole(tenant.WithTenantID(ctx, a.TenantID), tenant.Role(a.Role)), a.UserID)
		return eventrecord.Record(actorCtx, uc.outbox, events.DeviceAuthorized, device.ID, eventrecord.Data{
			"user_id": a.UserID, "name": a.DeviceName, "role": a.Role,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("exchangeDeviceCode: %w", err)
	}
	if refused {
		return nil, iamDomain.ErrDeviceCodeInvalid
	}
	session, err := mintDeviceSession(*device, uc.jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("exchangeDeviceCode: %w", err)
	}
	name, err := uc.companyName(ctx, device.TenantID)
	if err != nil {
		return nil, fmt.Errorf("exchangeDeviceCode: %w", err)
	}
	return &DeviceLogin{
		DeviceID: device.ID, DeviceToken: token, Session: session,
		UserID: device.UserID, Role: device.Role, TenantID: device.TenantID, TenantName: name,
	}, nil
}

// companyName is the shop's trading name, else its legal name.
func (uc *ExchangeDeviceCodeUseCase) companyName(ctx context.Context, tenantID string) (string, error) {
	var name string
	err := tenant.WithTenant(tenant.WithTenantID(ctx, tenantID), uc.db, func(ctx context.Context) error {
		p, err := uc.company.Get(ctx)
		if err != nil || p == nil {
			return err
		}
		name = strings.TrimSpace(p.TradingName)
		if name == "" {
			name = strings.TrimSpace(p.LegalName)
		}
		return nil
	})
	return name, err
}
