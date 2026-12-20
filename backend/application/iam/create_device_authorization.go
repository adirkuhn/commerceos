package iam

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// deviceCodeTTL: the app trades the one-time code within five minutes.
const deviceCodeTTL = 5 * time.Minute

type CreateDeviceAuthorizationInput struct {
	CodeChallenge string
	DeviceName    string
}

// DeviceAuthorizationCode is the one-time code for the app, shown once.
type DeviceAuthorizationCode struct {
	Code      string
	ExpiresAt time.Time
}

// CreateDeviceAuthorizationUseCase: the signed-in user on /mobile-login
// lets a phone connect as them. It makes a one-time code bound to the
// app's code_challenge (PKCE S256); only its hash is kept.
type CreateDeviceAuthorizationUseCase struct {
	db     *gorm.DB
	repo   iamDomain.DeviceAuthorizationRepository
	outbox eventrecord.Enqueuer
}

func NewCreateDeviceAuthorizationUseCase(db *gorm.DB, repo iamDomain.DeviceAuthorizationRepository, outbox eventrecord.Enqueuer) *CreateDeviceAuthorizationUseCase {
	return &CreateDeviceAuthorizationUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *CreateDeviceAuthorizationUseCase) Execute(ctx context.Context, in CreateDeviceAuthorizationInput) (*DeviceAuthorizationCode, error) {
	tenantID, userID, role := tenant.IDFromContext(ctx), tenant.UserIDFromContext(ctx), string(tenant.RoleFromContext(ctx))
	if tenantID == "" || userID == "" || !iamDomain.DeviceRoleAllowed(role) {
		return nil, iamDomain.ErrDeviceRoleNotAllowed
	}
	if !validChallenge(in.CodeChallenge) {
		return nil, iamDomain.ErrDeviceChallengeInvalid
	}
	name := strings.TrimSpace(in.DeviceName)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return nil, iamDomain.ErrDeviceNameInvalid
	}
	code, err := newDeviceSecret()
	if err != nil {
		return nil, fmt.Errorf("createDeviceAuthorization: %w", err)
	}
	now := time.Now()
	a := iamDomain.DeviceAuthorization{
		TenantID: tenantID, UserID: userID, Role: role, DeviceName: name,
		CodeHash: hashDeviceSecret(code), CodeChallenge: in.CodeChallenge,
		ExpiresAt: now.Add(deviceCodeTTL), CreatedAt: now,
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.repo.DeleteExpired(ctx, userID, now); err != nil {
			return err
		}
		if err := uc.repo.Create(ctx, &a); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeviceAuthorizationCreated, a.ID, eventrecord.Data{
			"device_name": name, "role": role, "expires_at": a.ExpiresAt,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("createDeviceAuthorization: %w", err)
	}
	return &DeviceAuthorizationCode{Code: code, ExpiresAt: a.ExpiresAt}, nil
}
