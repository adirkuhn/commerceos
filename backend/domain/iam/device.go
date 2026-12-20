package iam

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrDeviceCodeInvalid covers an unknown, expired or already used
	// one-time code and a wrong code_verifier alike: the app cannot tell
	// them apart, and the code is spent either way.
	ErrDeviceCodeInvalid = errs.New("DEVICE_CODE_INVALID", "the sign-in code is invalid, expired or already used")
	// ErrDeviceRevoked: the device token is unknown or the device was
	// revoked (also when the user's role changed or they were blocked or
	// removed). The app signs in again.
	ErrDeviceRevoked = errs.New("DEVICE_REVOKED", "this phone is no longer signed in")
	// ErrDeviceNotFound: no device with this id that the caller may see.
	ErrDeviceNotFound = errs.New("DEVICE_NOT_FOUND", "phone not found")
	// ErrDeviceChallengeInvalid: code_challenge is not a base64url
	// sha256 (43 characters).
	ErrDeviceChallengeInvalid = errs.New("DEVICE_CHALLENGE_INVALID", "the app sent an invalid sign-in challenge")
	// ErrDeviceNameInvalid: the device name is empty or too long.
	ErrDeviceNameInvalid = errs.New("DEVICE_NAME_INVALID", "the phone name must be 1 to 100 characters")
	// ErrDeviceRoleNotAllowed: only a shop's own users connect phones (a
	// super admin acts across shops and has none).
	ErrDeviceRoleNotAllowed = errs.New("DEVICE_ROLE_NOT_ALLOWED", "only a shop's own users can connect a phone")
)

// Device is a phone signed in to the shop with the CommerceOS app. Its
// token never expires; the app trades it for short access tokens until
// the device is revoked. Only TokenHash (sha256) is kept.
type Device struct {
	ID       string
	TenantID string
	UserID   string
	Name     string
	// Role is the role of the sign-in that connected the phone; sessions
	// carry it. A role change revokes the user's devices instead.
	Role       string
	TokenHash  string
	CreatedAt  time.Time
	LastSeenAt *time.Time
	RevokedAt  *time.Time
}

// DeviceAuthorization is the one-time code the /mobile-login page hands
// the app after the user signed in; the app trades it with the verifier
// of CodeChallenge. Only CodeHash (sha256) is kept.
type DeviceAuthorization struct {
	ID            string
	TenantID      string
	UserID        string
	Role          string
	DeviceName    string
	CodeHash      string
	CodeChallenge string
	ExpiresAt     time.Time
	UsedAt        *time.Time
	CreatedAt     time.Time
}

// DeviceRepository stores devices. Lookups by token hash run across
// tenants (the caller has no identity yet).
type DeviceRepository interface {
	Create(ctx context.Context, d *Device) error
	// FindByTokenHashForUpdate locks the device row; nil, nil when none.
	FindByTokenHashForUpdate(ctx context.Context, tokenHash string) (*Device, error)
	// FindByID: ErrDeviceNotFound when none (RLS hides other tenants').
	FindByID(ctx context.Context, id string) (*Device, error)
	// List the tenant's devices, newest first; only userID's when it is set.
	List(ctx context.Context, userID string) ([]Device, error)
	// ListActiveByUser: the user's devices not revoked yet.
	ListActiveByUser(ctx context.Context, userID string) ([]Device, error)
	Revoke(ctx context.Context, id string, at time.Time) error
	// TouchSession sets last_seen_at.
	TouchSession(ctx context.Context, id string, lastSeen time.Time) error
}

// DeviceAuthorizationRepository stores one-time codes.
type DeviceAuthorizationRepository interface {
	Create(ctx context.Context, a *DeviceAuthorization) error
	// DeleteExpired forgets the user's codes that expired before now.
	DeleteExpired(ctx context.Context, userID string, now time.Time) error
	// FindByCodeHashForUpdate locks the row; nil, nil when none.
	FindByCodeHashForUpdate(ctx context.Context, codeHash string) (*DeviceAuthorization, error)
	MarkUsed(ctx context.Context, id string, at time.Time) error
}

var roleRank = map[string]int{
	"customer_user":  1,
	"customer_admin": 2,
	"customer_owner": 3,
}

// DeviceRoleAllowed: the roles that may connect a phone -- a shop's own
// users (a super admin acts across shops).
func DeviceRoleAllowed(role string) bool { return roleRank[role] > 0 }

// DeviceLastSeenEvery: last_seen_at moves at most this often.
const DeviceLastSeenEvery = time.Hour

// SeenDue: the session should record last_seen_at now.
func (d Device) SeenDue(now time.Time) bool {
	return d.LastSeenAt == nil || now.Sub(*d.LastSeenAt) >= DeviceLastSeenEvery
}
