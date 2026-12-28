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

// CustomerContactChangeRepo keeps every change of a customer's contact
// details and preferences (customer_contact_changes, #344).
type CustomerContactChangeRepo struct{}

func NewCustomerContactChangeRepo() *CustomerContactChangeRepo { return &CustomerContactChangeRepo{} }

var _ customersDomain.ContactChangeRepository = (*CustomerContactChangeRepo)(nil)

type customerContactChangeModel struct {
	ID         string    `gorm:"column:id;type:uuid;primaryKey;default:gen_random_uuid()"`
	TenantID   string    `gorm:"column:tenant_id;type:uuid"`
	CustomerID string    `gorm:"column:customer_id;type:uuid"`
	Field      string    `gorm:"column:field"`
	OldValue   string    `gorm:"column:old_value"`
	NewValue   string    `gorm:"column:new_value"`
	Actor      string    `gorm:"column:actor"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

func (customerContactChangeModel) TableName() string { return "customer_contact_changes" }

func (r *CustomerContactChangeRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("customerContactChangeRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *CustomerContactChangeRepo) Add(ctx context.Context, c *customersDomain.ContactChange) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	m := customerContactChangeModel{TenantID: tenant.IDFromContext(ctx), CustomerID: c.CustomerID, Field: c.Field,
		OldValue: c.OldValue, NewValue: c.NewValue, Actor: c.Actor, CreatedAt: c.CreatedAt}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("customerContactChangeRepo.Add: %w", err)
	}
	c.ID, c.TenantID = m.ID, m.TenantID
	return nil
}

func (r *CustomerContactChangeRepo) ListByCustomer(ctx context.Context, customerID string) ([]customersDomain.ContactChange, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []customerContactChangeModel
	if err := tx.Where("customer_id = ?", customerID).Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("customerContactChangeRepo.ListByCustomer: %w", err)
	}
	out := make([]customersDomain.ContactChange, len(rows))
	for i, m := range rows {
		out[i] = customersDomain.ContactChange{ID: m.ID, TenantID: m.TenantID, CustomerID: m.CustomerID, Field: m.Field,
			OldValue: m.OldValue, NewValue: m.NewValue, Actor: m.Actor, CreatedAt: m.CreatedAt}
	}
	return out, nil
}
