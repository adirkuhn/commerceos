package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
	"gorm.io/gorm"
)

// CustomerPhoneVerificationRepo keeps the one-time codes sent to confirm
// a WhatsApp number (customer_phone_verifications, #344).
type CustomerPhoneVerificationRepo struct{}

func NewCustomerPhoneVerificationRepo() *CustomerPhoneVerificationRepo {
	return &CustomerPhoneVerificationRepo{}
}

var _ customersDomain.PhoneVerificationRepository = (*CustomerPhoneVerificationRepo)(nil)

type customerPhoneVerificationModel struct {
	ID          string     `gorm:"column:id;type:uuid;primaryKey;default:gen_random_uuid()"`
	TenantID    string     `gorm:"column:tenant_id;type:uuid"`
	CustomerID  string     `gorm:"column:customer_id;type:uuid"`
	Method      string     `gorm:"column:method"`
	PhoneE164   string     `gorm:"column:phone_e164"`
	CodeHash    []byte     `gorm:"column:code_hash"`
	ExpiresAt   time.Time  `gorm:"column:expires_at"`
	Attempts    int        `gorm:"column:attempts"`
	ConfirmedAt *time.Time `gorm:"column:confirmed_at"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	// TrackingChannel is a link's channel to set on confirmation (#374).
	TrackingChannel string `gorm:"column:tracking_channel"`
	// SalesOrderID is a link's order, for the replies' language (#386).
	SalesOrderID *string `gorm:"column:sales_order_id"`
}

func (customerPhoneVerificationModel) TableName() string { return "customer_phone_verifications" }

func (r *CustomerPhoneVerificationRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("customerPhoneVerificationRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *CustomerPhoneVerificationRepo) Create(ctx context.Context, v *customersDomain.PhoneVerification) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := customerPhoneVerificationModel{TenantID: tenant.IDFromContext(ctx), CustomerID: v.CustomerID, Method: v.Method, PhoneE164: v.PhoneE164,
		CodeHash: v.CodeHash, ExpiresAt: v.ExpiresAt, CreatedAt: v.CreatedAt, TrackingChannel: string(v.TrackingChannel), SalesOrderID: v.SalesOrderID}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("customerPhoneVerificationRepo.Create: %w", err)
	}
	v.ID, v.TenantID = m.ID, m.TenantID
	return nil
}

func (r *CustomerPhoneVerificationRepo) FindByID(ctx context.Context, id string) (*customersDomain.PhoneVerification, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	return r.first(tx.Where("id = ?", id), "FindByID")
}

func (r *CustomerPhoneVerificationRepo) FindLink(ctx context.Context, tokenHash []byte) (*customersDomain.PhoneVerification, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	return r.first(tx.Where("method = ? AND code_hash = ?", customersDomain.MethodLink, tokenHash), "FindLink")
}

func (r *CustomerPhoneVerificationRepo) first(q *gorm.DB, op string) (*customersDomain.PhoneVerification, error) {
	var m customerPhoneVerificationModel
	if err := q.First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, customersDomain.ErrPhoneVerificationNotFound
		}
		return nil, fmt.Errorf("customerPhoneVerificationRepo.%s: %w", op, err)
	}
	return &customersDomain.PhoneVerification{ID: m.ID, TenantID: m.TenantID, CustomerID: m.CustomerID, Method: m.Method, PhoneE164: m.PhoneE164,
		CodeHash: m.CodeHash, ExpiresAt: m.ExpiresAt, Attempts: m.Attempts, ConfirmedAt: m.ConfirmedAt, CreatedAt: m.CreatedAt,
		TrackingChannel: customersDomain.TrackingChannel(m.TrackingChannel), SalesOrderID: m.SalesOrderID}, nil
}

func (r *CustomerPhoneVerificationRepo) Save(ctx context.Context, v *customersDomain.PhoneVerification) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&customerPhoneVerificationModel{}).Where("id = ?", v.ID).
		Updates(map[string]any{"attempts": v.Attempts, "confirmed_at": v.ConfirmedAt, "phone_e164": v.PhoneE164})
	if res.Error != nil {
		return fmt.Errorf("customerPhoneVerificationRepo.Save: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return customersDomain.ErrPhoneVerificationNotFound
	}
	return nil
}

func (r *CustomerPhoneVerificationRepo) CountSince(ctx context.Context, phone, customerID string, since time.Time) (int, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, 0, err
	}
	var out struct{ ToNumber, ForCustomer int }
	err = tx.Raw(`SELECT COUNT(*) FILTER (WHERE phone_e164 = ?) AS to_number, COUNT(*) FILTER (WHERE customer_id = ?) AS for_customer
		FROM customer_phone_verifications WHERE method = ? AND created_at >= ? AND (phone_e164 = ? OR customer_id = ?)`,
		phone, customerID, customersDomain.MethodCode, since, phone, customerID).Scan(&out).Error
	if err != nil {
		return 0, 0, fmt.Errorf("customerPhoneVerificationRepo.CountSince: %w", err)
	}
	return out.ToNumber, out.ForCustomer, nil
}

func (r *CustomerPhoneVerificationRepo) CountLinksSince(ctx context.Context, customerID string, since time.Time) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	err = tx.Model(&customerPhoneVerificationModel{}).
		Where("customer_id = ? AND method = ? AND created_at >= ?", customerID, customersDomain.MethodLink, since).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("customerPhoneVerificationRepo.CountLinksSince: %w", err)
	}
	return int(n), nil
}
