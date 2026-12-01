package repositories

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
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
	Kind        string    `gorm:"column:kind"`
	Name        string    `gorm:"column:name"`
	IsDefault   bool      `gorm:"column:is_default"`
	Style       string    `gorm:"column:style"`
	AccentColor string    `gorm:"column:accent_color"`
	Font        string    `gorm:"column:font"`
	LogoSide    string    `gorm:"column:logo_side"`
	AddressSide string    `gorm:"column:address_side"`
	Footer      string    `gorm:"column:footer"`
	LogoType    *string   `gorm:"column:logo_type"`
	LogoData    []byte    `gorm:"column:logo_data"`
	LogoSize    string    `gorm:"column:logo_size"`
	TextSize    string    `gorm:"column:text_size"`
	HiddenDet   wordArray `gorm:"column:hidden_details;type:text[]"`
	HiddenFacts wordArray `gorm:"column:hidden_facts;type:text[]"`
	HidePayment bool      `gorm:"column:hide_payment_text"`
	PaymentQR   bool      `gorm:"column:show_payment_qr"`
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
	if err := tx.Order("array_position(ARRAY['quote', 'order', 'invoice'], kind), lower(name)").Find(&rows).Error; err != nil {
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
		return layoutConstraintError("Create", err)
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
		"logo_type", "logo_data", "logo_size", "text_size", "hidden_details", "hidden_facts", "hide_payment_text", "show_payment_qr", "updated_at").Updates(&m)
	if res.Error != nil {
		return layoutConstraintError("Update", res.Error)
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

// MakeDefault makes the layout its kind's default and the kind's other
// layouts not (in that order, for the one-default index).
func (r *LayoutRepo) MakeDefault(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var m layoutModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return layouts.ErrNotFound
		}
		return fmt.Errorf("layoutRepo.MakeDefault: %w", err)
	}
	if err := tx.Model(&layoutModel{}).Where("kind = ? AND id <> ? AND is_default", m.Kind, id).Update("is_default", false).Error; err != nil {
		return fmt.Errorf("layoutRepo.MakeDefault: %w", err)
	}
	if err := tx.Model(&layoutModel{}).Where("id = ?", id).Update("is_default", true).Error; err != nil {
		return fmt.Errorf("layoutRepo.MakeDefault: %w", err)
	}
	return nil
}

// layoutPickError reads a document's refused layout pick: a layout of
// another type (migration 278's trigger) or of another shop, or a deleted
// one (the composite foreign key, named <table>_layout_fkey). nil when err
// is about something else.
func layoutPickError(table string, err error) error {
	switch {
	case strings.Contains(err.Error(), "LAYOUT_WRONG_KIND"):
		return layouts.ErrWrongKind
	case strings.Contains(err.Error(), table+"_layout_fkey"):
		return layouts.ErrNotFound
	}
	return nil
}

func layoutConstraintError(op string, err error) error {
	if strings.Contains(err.Error(), "document_layouts_tenant_kind_name_idx") {
		return layouts.ErrNameTaken
	}
	return fmt.Errorf("layoutRepo.%s: %w", op, err)
}

func toLayout(m layoutModel) layouts.Layout {
	l := layouts.Layout{ID: m.ID, TenantID: m.TenantID, Kind: layouts.Kind(m.Kind), Name: m.Name, IsDefault: m.IsDefault, Style: layouts.Style(m.Style), AccentColor: m.AccentColor,
		Font: layouts.Font(m.Font), LogoSide: layouts.Side(m.LogoSide), AddressSide: layouts.Side(m.AddressSide), Footer: m.Footer,
		LogoSize: layouts.LogoSize(m.LogoSize), TextSize: layouts.TextSize(m.TextSize), HidePaymentText: m.HidePayment, ShowPaymentQR: m.PaymentQR,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	for _, d := range m.HiddenDet {
		l.HiddenDetails = append(l.HiddenDetails, layouts.SenderDetail(d))
	}
	for _, f := range m.HiddenFacts {
		l.HiddenFacts = append(l.HiddenFacts, layouts.Fact(f))
	}
	if m.LogoType != nil {
		l.Logo = &layouts.Logo{ContentType: *m.LogoType, Data: m.LogoData}
	}
	return l
}

func fromLayout(l *layouts.Layout) layoutModel {
	m := layoutModel{ID: l.ID, TenantID: l.TenantID, Kind: string(l.Kind), Name: l.Name, IsDefault: l.IsDefault, Style: string(l.Style), AccentColor: l.AccentColor, Font: string(l.Font),
		LogoSide: string(l.LogoSide), AddressSide: string(l.AddressSide), Footer: l.Footer,
		LogoSize: string(l.LogoSize), TextSize: string(l.TextSize), HidePayment: l.HidePaymentText, PaymentQR: l.ShowPaymentQR,
		HiddenDet: wordArray{}, HiddenFacts: wordArray{}, CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt}
	if m.LogoSize == "" {
		m.LogoSize = string(layouts.LogoMedium)
	}
	if m.TextSize == "" {
		m.TextSize = string(layouts.TextNormal)
	}
	for _, d := range l.HiddenDetails {
		m.HiddenDet = append(m.HiddenDet, string(d))
	}
	for _, f := range l.HiddenFacts {
		m.HiddenFacts = append(m.HiddenFacts, string(f))
	}
	if l.Logo != nil {
		t := l.Logo.ContentType
		m.LogoType, m.LogoData = &t, l.Logo.Data
	}
	return m
}

// wordArray is a Postgres text[] of plain words (no quotes, commas or
// spaces), as the layout's hidden details and facts are.
type wordArray []string

func (a wordArray) Value() (driver.Value, error) { return "{" + strings.Join(a, ",") + "}", nil }

func (a *wordArray) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	case nil:
		*a = nil
		return nil
	default:
		return fmt.Errorf("wordArray: cannot scan %T", src)
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	*a = wordArray{}
	if s == "" {
		return nil
	}
	for _, w := range strings.Split(s, ",") {
		*a = append(*a, strings.Trim(w, `"`))
	}
	return nil
}
