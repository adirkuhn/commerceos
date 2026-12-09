package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// OrderDraftRepo stores omsDomain.OrderDraft in sales_order_drafts.
type OrderDraftRepo struct{ db *gorm.DB }

func NewOrderDraftRepo(db *gorm.DB) *OrderDraftRepo { return &OrderDraftRepo{db: db} }

var _ omsDomain.OrderDraftRepository = (*OrderDraftRepo)(nil)

type orderDraftModel struct {
	ID        string    `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string    `gorm:"column:tenant_id"`
	Content   []byte    `gorm:"column:content;type:jsonb"`
	CreatedBy string    `gorm:"column:created_by"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (orderDraftModel) TableName() string { return "sales_order_drafts" }

func (r *OrderDraftRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("orderDraftRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *OrderDraftRepo) Create(ctx context.Context, d *omsDomain.OrderDraft) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := orderDraftModel{TenantID: d.TenantID, Content: d.Content, CreatedBy: d.CreatedBy, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("orderDraftRepo.Create: %w", err)
	}
	d.ID = m.ID
	return nil
}

func (r *OrderDraftRepo) FindByID(ctx context.Context, id string) (*omsDomain.OrderDraft, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m orderDraftModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, omsDomain.ErrDraftNotFound
		}
		return nil, fmt.Errorf("orderDraftRepo.FindByID: %w", err)
	}
	d := toOrderDraft(m)
	return &d, nil
}

func (r *OrderDraftRepo) List(ctx context.Context, limit int) ([]omsDomain.OrderDraft, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []orderDraftModel
	if err := tx.Order("updated_at DESC, id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("orderDraftRepo.List: %w", err)
	}
	out := make([]omsDomain.OrderDraft, len(rows))
	for i, m := range rows {
		out[i] = toOrderDraft(m)
	}
	return out, nil
}

func (r *OrderDraftRepo) Update(ctx context.Context, d *omsDomain.OrderDraft) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&orderDraftModel{}).Where("id = ?", d.ID).Updates(map[string]any{"content": []byte(d.Content), "updated_at": d.UpdatedAt})
	if res.Error != nil {
		return fmt.Errorf("orderDraftRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return omsDomain.ErrDraftNotFound
	}
	return nil
}

func (r *OrderDraftRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&orderDraftModel{})
	if res.Error != nil {
		return fmt.Errorf("orderDraftRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return omsDomain.ErrDraftNotFound
	}
	return nil
}

func toOrderDraft(m orderDraftModel) omsDomain.OrderDraft {
	return omsDomain.OrderDraft{ID: m.ID, TenantID: m.TenantID, Content: json.RawMessage(m.Content), CreatedBy: m.CreatedBy,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}
