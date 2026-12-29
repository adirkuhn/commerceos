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
	// ErrDeviceRoleNotAllowed: the sign-in names no user or an unknown
	// role. Every real role may connect a phone; this fails closed for
	// anything else.
	ErrDeviceRoleNotAllowed = errs.New("DEVICE_ROLE_NOT_ALLOWED", "this sign-in cannot connect a phone")
	// ErrDeviceShopRequired: the sign-in has no shop (a super admin acting
	// across shops). A phone always belongs to one shop.
	ErrDeviceShopRequired = errs.New("DEVICE_SHOP_REQUIRED", "connect a phone from a shop account")
	// ErrDeviceSignInRequired: only a person's own sign-in (an lm2 token)
	// may connect a phone, never a scanner's or a phone's session token.
	ErrDeviceSignInRequired = errs.New("DEVICE_SIGNIN_REQUIRED", "sign in yourself to connect a phone")
	// ErrScannerSessionRequired: only a scanner's own session is renewed
	// as a scanner session, never a person's sign-in or a phone's token.
	ErrScannerSessionRequired = errs.New("SCANNER_SESSION_REQUIRED", "only a scanner session can be renewed")
)

// Device is a phone signed in to the shop with the CommerceOS app. The
// app trades its token for short access tokens until the device is
// revoked or expires (Expired). Only TokenHash (sha256) is kept.
type Device struct {
	ID       string
	TenantID string
	UserID   string
	Name     string
	// Role is the role of the sign-in that connected the phone (a super
	// admin's is customer_owner, see DeviceRoleFor); sessions carry it.
	// A role change revokes the user's devices instead.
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

// roleRank: the roles a phone may carry, lowest first. A phone keeps
// the role it was authorized with, so it never ranks above that sign-in.
var roleRank = map[string]int{
	"customer_user":  1,
	"customer_admin": 2,
	"customer_owner": 3,
}

// DeviceRoleAllowed: the roles a phone may carry -- a shop's own roles.
// Anything else (super_admin, unknown, empty) fails closed.
func DeviceRoleAllowed(role string) bool { return roleRank[role] > 0 }

// DeviceRoleFor is the role a phone gets from the sign-in that connects
// it, in the shop tenantID. A shop role keeps its own role. A super admin
// connects as the owner of the shop in their token: a phone never carries
// super_admin or bypasses RLS. Without a shop: ErrDeviceShopRequired; an
// unknown role: ErrDeviceRoleNotAllowed.
func DeviceRoleFor(signInRole, tenantID string) (string, error) {
	role := signInRole
	if role == "super_admin" {
		role = "customer_owner"
	}
	if !DeviceRoleAllowed(role) {
		return "", ErrDeviceRoleNotAllowed
	}
	if tenantID == "" {
		return "", ErrDeviceShopRequired
	}
	return role, nil
}

// DeviceUnusedLimit: a phone unused for longer is refused and revoked at
// its next session call. The one place for the limit (a default until
// the owner decides).
const DeviceUnusedLimit = 90 * 24 * time.Hour

// DeviceExpiredInactive: why an expired phone was revoked, on its
// iam.device.revoked event.
const DeviceExpiredInactive = "inactive"

// Expired: unused for longer than DeviceUnusedLimit, counted from
// last_seen_at, or from created_at when it was never seen.
func (d Device) Expired(now time.Time) bool {
	seen := d.CreatedAt
	if d.LastSeenAt != nil {
		seen = *d.LastSeenAt
	}
	return now.Sub(seen) > DeviceUnusedLimit
}

// DeviceLastSeenEvery: last_seen_at moves at most this often.
const DeviceLastSeenEvery = time.Hour

// SeenDue: the session should record last_seen_at now.
func (d Device) SeenDue(now time.Time) bool {
	return d.LastSeenAt == nil || now.Sub(*d.LastSeenAt) >= DeviceLastSeenEvery
}
