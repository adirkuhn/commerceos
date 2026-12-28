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

// CustomerEmailChangeRepo keeps requests to change a customer's email
// address (customer_email_changes, #344).
type CustomerEmailChangeRepo struct{}

func NewCustomerEmailChangeRepo() *CustomerEmailChangeRepo { return &CustomerEmailChangeRepo{} }

var _ customersDomain.EmailChangeRepository = (*CustomerEmailChangeRepo)(nil)

type customerEmailChangeModel struct {
	ID          string     `gorm:"column:id;type:uuid;primaryKey;default:gen_random_uuid()"`
	TenantID    string     `gorm:"column:tenant_id;type:uuid"`
	CustomerID  string     `gorm:"column:customer_id;type:uuid"`
	OldEmail    string     `gorm:"column:old_email"`
	NewEmail    string     `gorm:"column:new_email"`
	TokenHash   []byte     `gorm:"column:token_hash"`
	Status      string     `gorm:"column:status"`
	ExpiresAt   time.Time  `gorm:"column:expires_at"`
	RequestedBy string     `gorm:"column:requested_by"`
	ConfirmedAt *time.Time `gorm:"column:confirmed_at"`
	DecidedAt   *time.Time `gorm:"column:decided_at"`
	DecidedBy   string     `gorm:"column:decided_by"`
	Reason      string     `gorm:"column:reason"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
}

func (customerEmailChangeModel) TableName() string { return "customer_email_changes" }

func (m customerEmailChangeModel) toDomain() customersDomain.EmailChange {
	return customersDomain.EmailChange{ID: m.ID, TenantID: m.TenantID, CustomerID: m.CustomerID, OldEmail: m.OldEmail, NewEmail: m.NewEmail,
		TokenHash: m.TokenHash, Status: customersDomain.EmailChangeStatus(m.Status), ExpiresAt: m.ExpiresAt, RequestedBy: m.RequestedBy,
		ConfirmedAt: m.ConfirmedAt, DecidedAt: m.DecidedAt, DecidedBy: m.DecidedBy, Reason: m.Reason, CreatedAt: m.CreatedAt}
}

func (r *CustomerEmailChangeRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("customerEmailChangeRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *CustomerEmailChangeRepo) Create(ctx context.Context, e *customersDomain.EmailChange) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := customerEmailChangeModel{TenantID: tenant.IDFromContext(ctx), CustomerID: e.CustomerID, OldEmail: e.OldEmail, NewEmail: e.NewEmail,
		TokenHash: e.TokenHash, Status: string(e.Status), ExpiresAt: e.ExpiresAt, RequestedBy: e.RequestedBy, CreatedAt: e.CreatedAt}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("customerEmailChangeRepo.Create: %w", err)
	}
	e.ID, e.TenantID = m.ID, m.TenantID
	return nil
}

func (r *CustomerEmailChangeRepo) first(ctx context.Context, op string, query string, args ...any) (*customersDomain.EmailChange, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m customerEmailChangeModel
	if err := tx.Where(query, args...).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, customersDomain.ErrEmailChangeNotFound
		}
		return nil, fmt.Errorf("customerEmailChangeRepo.%s: %w", op, err)
	}
	e := m.toDomain()
	return &e, nil
}

func (r *CustomerEmailChangeRepo) FindByID(ctx context.Context, id string) (*customersDomain.EmailChange, error) {
	return r.first(ctx, "FindByID", "id = ?", id)
}

func (r *CustomerEmailChangeRepo) FindByTokenHash(ctx context.Context, hash []byte) (*customersDomain.EmailChange, error) {
	return r.first(ctx, "FindByTokenHash", "token_hash = ?", hash)
}

func (r *CustomerEmailChangeRepo) list(ctx context.Context, op string, query string, args ...any) ([]customersDomain.EmailChange, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []customerEmailChangeModel
	if err := tx.Where(query, args...).Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("customerEmailChangeRepo.%s: %w", op, err)
	}
	out := make([]customersDomain.EmailChange, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, nil
}

func (r *CustomerEmailChangeRepo) ListByCustomer(ctx context.Context, customerID string) ([]customersDomain.EmailChange, error) {
	return r.list(ctx, "ListByCustomer", "customer_id = ?", customerID)
}

func (r *CustomerEmailChangeRepo) ListOpen(ctx context.Context) ([]customersDomain.EmailChange, error) {
	return r.list(ctx, "ListOpen", "status IN ?", []string{string(customersDomain.EmailChangePending), string(customersDomain.EmailChangeConfirmed)})
}

func (r *CustomerEmailChangeRepo) Save(ctx context.Context, e *customersDomain.EmailChange) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&customerEmailChangeModel{}).Where("id = ?", e.ID).Updates(map[string]any{
		"status": string(e.Status), "confirmed_at": e.ConfirmedAt, "decided_at": e.DecidedAt, "decided_by": e.DecidedBy, "reason": e.Reason,
	})
	if res.Error != nil {
		return fmt.Errorf("customerEmailChangeRepo.Save: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return customersDomain.ErrEmailChangeNotFound
	}
	return nil
}
