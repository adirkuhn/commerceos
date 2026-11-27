package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// LayoutRepo stores layouts.Layout in document_layouts, the logo with it.
type LayoutRepo struct{ db *gorm.DB }

func NewLayoutRepo(db *gorm.DB) *LayoutRepo { return &LayoutRepo{db: db} }

var _ layouts.Repository = (*LayoutRepo)(nil)

type layoutModel struct {
	ID          string    `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID    string    `gorm:"column:tenant_id"`
	Name        string    `gorm:"column:name"`
	Style       string    `gorm:"column:style"`
	AccentColor string    `gorm:"column:accent_color"`
	Font        string    `gorm:"column:font"`
	LogoSide    string    `gorm:"column:logo_side"`
	AddressSide string    `gorm:"column:address_side"`
	Footer      string    `gorm:"column:footer"`
	LogoType    *string   `gorm:"column:logo_type"`
	LogoData    []byte    `gorm:"column:logo_data"`
	IsDefault   bool      `gorm:"column:is_default"`
	CreatedAt   time.Time `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt   time.Time `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (layoutModel) TableName() string { return "document_layouts" }

func (r *LayoutRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("layoutRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *LayoutRepo) List(ctx context.Context) ([]layouts.Layout, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []layoutModel
	if err := tx.Order("is_default DESC, name, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("layoutRepo.List: %w", err)
	}
	out := make([]layouts.Layout, len(rows))
	for i, m := range rows {
		out[i] = toLayout(m)
	}
	return out, nil
}

func (r *LayoutRepo) Get(ctx context.Context, id string) (*layouts.Layout, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m layoutModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, layouts.ErrNotFound
		}
		return nil, fmt.Errorf("layoutRepo.Get: %w", err)
	}
	l := toLayout(m)
	return &l, nil
}

func (r *LayoutRepo) Create(ctx context.Context, l *layouts.Layout) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := fromLayout(l)
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("layoutRepo.Create: %w", err)
	}
	l.ID = m.ID
	return nil
}

func (r *LayoutRepo) Update(ctx context.Context, l *layouts.Layout) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := fromLayout(l)
	res := tx.Model(&layoutModel{}).Where("id = ?", l.ID).Select("name", "style", "accent_color", "font", "logo_side", "address_side", "footer",
		"logo_type", "logo_data", "updated_at").Updates(&m)
	if res.Error != nil {
		return fmt.Errorf("layoutRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return layouts.ErrNotFound
	}
	return nil
}

func (r *LayoutRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&layoutModel{})
	if res.Error != nil {
		return fmt.Errorf("layoutRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return layouts.ErrNotFound
	}
	return nil
}

func (r *LayoutRepo) SetDefault(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&layoutModel{}).Where("is_default AND id <> ?", id).Update("is_default", false).Error; err != nil {
		return fmt.Errorf("layoutRepo.SetDefault: %w", err)
	}
	res := tx.Model(&layoutModel{}).Where("id = ?", id).Update("is_default", true)
	if res.Error != nil {
		return fmt.Errorf("layoutRepo.SetDefault: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return layouts.ErrNotFound
	}
	return nil
}

func toLayout(m layoutModel) layouts.Layout {
	l := layouts.Layout{ID: m.ID, TenantID: m.TenantID, Name: m.Name, Style: layouts.Style(m.Style), AccentColor: m.AccentColor,
		Font: layouts.Font(m.Font), LogoSide: layouts.Side(m.LogoSide), AddressSide: layouts.Side(m.AddressSide), Footer: m.Footer,
		IsDefault: m.IsDefault, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	if m.LogoType != nil {
		l.Logo = &layouts.Logo{ContentType: *m.LogoType, Data: m.LogoData}
	}
	return l
}

func fromLayout(l *layouts.Layout) layoutModel {
	m := layoutModel{ID: l.ID, TenantID: l.TenantID, Name: l.Name, Style: string(l.Style), AccentColor: l.AccentColor, Font: string(l.Font),
		LogoSide: string(l.LogoSide), AddressSide: string(l.AddressSide), Footer: l.Footer, IsDefault: l.IsDefault,
		CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt}
	if l.Logo != nil {
		t := l.Logo.ContentType
		m.LogoType, m.LogoData = &t, l.Logo.Data
	}
	return m
}
