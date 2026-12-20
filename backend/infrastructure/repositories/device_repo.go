package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type deviceModel struct {
	ID         string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID   string `gorm:"type:uuid"`
	UserID     string `gorm:"type:uuid"`
	Name       string
	Role       string
	TokenHash  string
	CreatedAt  time.Time
	LastSeenAt *time.Time
	RevokedAt  *time.Time
}

func (deviceModel) TableName() string { return "iam_devices" }

// DeviceRepo stores phones signed in with the CommerceOS app.
type DeviceRepo struct{ db *gorm.DB }

func NewDeviceRepo(db *gorm.DB) *DeviceRepo { return &DeviceRepo{db: db} }

var _ iamDomain.DeviceRepository = (*DeviceRepo)(nil)

func (r *DeviceRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("deviceRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *DeviceRepo) Create(ctx context.Context, d *iamDomain.Device) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := deviceModel{
		ID: d.ID, TenantID: d.TenantID, UserID: d.UserID, Name: d.Name, Role: d.Role, TokenHash: d.TokenHash,
		CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt, RevokedAt: d.RevokedAt,
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("deviceRepo.Create: %w", err)
	}
	d.ID = m.ID
	return nil
}

func (r *DeviceRepo) FindByTokenHashForUpdate(ctx context.Context, tokenHash string) (*iamDomain.Device, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []deviceModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token_hash = ?", tokenHash).Limit(1).Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("deviceRepo.FindByTokenHashForUpdate: %w", err)
	}
	if len(ms) == 0 {
		return nil, nil
	}
	d := toDevice(ms[0])
	return &d, nil
}

func (r *DeviceRepo) FindByID(ctx context.Context, id string) (*iamDomain.Device, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []deviceModel
	if err := tx.Where("id = ?", id).Limit(1).Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("deviceRepo.FindByID: %w", err)
	}
	if len(ms) == 0 {
		return nil, iamDomain.ErrDeviceNotFound
	}
	d := toDevice(ms[0])
	return &d, nil
}

// deviceListMax bounds a list: a shop has a handful of phones per user.
const deviceListMax = 500

func (r *DeviceRepo) List(ctx context.Context, userID string) ([]iamDomain.Device, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Order("created_at DESC, id").Limit(deviceListMax)
	if userID != "" {
		q = q.Where("user_id = ?", userID)
	}
	var ms []deviceModel
	if err := q.Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("deviceRepo.List: %w", err)
	}
	return toDevices(ms), nil
}

func (r *DeviceRepo) ListActiveByUser(ctx context.Context, userID string) ([]iamDomain.Device, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []deviceModel
	if err := tx.Where("user_id = ? AND revoked_at IS NULL", userID).Order("created_at DESC, id").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("deviceRepo.ListActiveByUser: %w", err)
	}
	return toDevices(ms), nil
}

func (r *DeviceRepo) Revoke(ctx context.Context, id string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&deviceModel{}).Where("id = ? AND revoked_at IS NULL", id).Update("revoked_at", at)
	if res.Error != nil {
		return fmt.Errorf("deviceRepo.Revoke: %w", res.Error)
	}
	return nil
}

func (r *DeviceRepo) TouchSession(ctx context.Context, id string, lastSeen time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&deviceModel{}).Where("id = ?", id).Update("last_seen_at", lastSeen).Error; err != nil {
		return fmt.Errorf("deviceRepo.TouchSession: %w", err)
	}
	return nil
}

func toDevice(m deviceModel) iamDomain.Device {
	return iamDomain.Device{
		ID: m.ID, TenantID: m.TenantID, UserID: m.UserID, Name: m.Name, Role: m.Role, TokenHash: m.TokenHash,
		CreatedAt: m.CreatedAt, LastSeenAt: m.LastSeenAt, RevokedAt: m.RevokedAt,
	}
}

func toDevices(ms []deviceModel) []iamDomain.Device {
	out := make([]iamDomain.Device, len(ms))
	for i, m := range ms {
		out[i] = toDevice(m)
	}
	return out
}

type deviceAuthorizationModel struct {
	ID            string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID      string `gorm:"type:uuid"`
	UserID        string `gorm:"type:uuid"`
	Role          string
	DeviceName    string
	CodeHash      string
	CodeChallenge string
	ExpiresAt     time.Time
	UsedAt        *time.Time
	CreatedAt     time.Time
}

func (deviceAuthorizationModel) TableName() string { return "iam_device_authorizations" }

// DeviceAuthorizationRepo stores the one-time codes of /mobile-login.
type DeviceAuthorizationRepo struct{ db *gorm.DB }

func NewDeviceAuthorizationRepo(db *gorm.DB) *DeviceAuthorizationRepo {
	return &DeviceAuthorizationRepo{db: db}
}

var _ iamDomain.DeviceAuthorizationRepository = (*DeviceAuthorizationRepo)(nil)

func (r *DeviceAuthorizationRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("deviceAuthorizationRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *DeviceAuthorizationRepo) Create(ctx context.Context, a *iamDomain.DeviceAuthorization) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := deviceAuthorizationModel{
		ID: a.ID, TenantID: a.TenantID, UserID: a.UserID, Role: a.Role, DeviceName: a.DeviceName,
		CodeHash: a.CodeHash, CodeChallenge: a.CodeChallenge, ExpiresAt: a.ExpiresAt, UsedAt: a.UsedAt, CreatedAt: a.CreatedAt,
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("deviceAuthorizationRepo.Create: %w", err)
	}
	a.ID = m.ID
	return nil
}

func (r *DeviceAuthorizationRepo) DeleteExpired(ctx context.Context, userID string, now time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("user_id = ? AND expires_at < ?", userID, now).Delete(&deviceAuthorizationModel{}).Error; err != nil {
		return fmt.Errorf("deviceAuthorizationRepo.DeleteExpired: %w", err)
	}
	return nil
}

func (r *DeviceAuthorizationRepo) FindByCodeHashForUpdate(ctx context.Context, codeHash string) (*iamDomain.DeviceAuthorization, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []deviceAuthorizationModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code_hash = ?", codeHash).Limit(1).Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("deviceAuthorizationRepo.FindByCodeHashForUpdate: %w", err)
	}
	if len(ms) == 0 {
		return nil, nil
	}
	m := ms[0]
	return &iamDomain.DeviceAuthorization{
		ID: m.ID, TenantID: m.TenantID, UserID: m.UserID, Role: m.Role, DeviceName: m.DeviceName,
		CodeHash: m.CodeHash, CodeChallenge: m.CodeChallenge, ExpiresAt: m.ExpiresAt, UsedAt: m.UsedAt, CreatedAt: m.CreatedAt,
	}, nil
}

func (r *DeviceAuthorizationRepo) MarkUsed(ctx context.Context, id string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&deviceAuthorizationModel{}).Where("id = ?", id).Update("used_at", at).Error; err != nil {
		return fmt.Errorf("deviceAuthorizationRepo.MarkUsed: %w", err)
	}
	return nil
}
