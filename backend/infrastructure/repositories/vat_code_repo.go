package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type vatCodeModel struct {
	ID              string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID        string `gorm:"type:uuid"`
	Key             string
	Name            string
	Kind            string
	RateBasisPoints int
	Boxes           jsonbValue[[]string] `gorm:"type:jsonb;not null"`
	Active          bool
	Position        int
	IsDefault       bool
	CreatedAt       time.Time
}

func (vatCodeModel) TableName() string { return "vat_codes" }

// VATCodeRepo stores vat.Codes; RLS scopes it to the tenant in ctx.
type VATCodeRepo struct{ db *gorm.DB }

func NewVATCodeRepo(db *gorm.DB) *VATCodeRepo { return &VATCodeRepo{db: db} }

func (r *VATCodeRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("vatCodeRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *VATCodeRepo) List(ctx context.Context) ([]vat.Code, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []vatCodeModel
	if err := tx.Order("position, name").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("vatCodeRepo.List: %w", err)
	}
	out := make([]vat.Code, 0, len(rows))
	for _, m := range rows {
		out = append(out, vat.Code{
			ID: m.ID, TenantID: m.TenantID, Key: m.Key, Name: m.Name, Kind: vat.Kind(m.Kind),
			RateBasisPoints: m.RateBasisPoints, Boxes: m.Boxes.V, Active: m.Active, Position: m.Position, IsDefault: m.IsDefault,
		})
	}
	return out, nil
}

// CreateAll inserts the codes and fills in their ids.
func (r *VATCodeRepo) CreateAll(ctx context.Context, codes []vat.Code) error {
	if len(codes) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	rows := make([]vatCodeModel, len(codes))
	for i, c := range codes {
		boxes := c.Boxes
		if boxes == nil {
			boxes = []string{}
		}
		rows[i] = vatCodeModel{
			TenantID: c.TenantID, Key: c.Key, Name: c.Name, Kind: string(c.Kind), RateBasisPoints: c.RateBasisPoints,
			Boxes: jsonbValue[[]string]{V: boxes}, Active: c.Active, Position: c.Position, IsDefault: c.IsDefault, CreatedAt: time.Now().UTC(),
		}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("vatCodeRepo.CreateAll: %w", err)
	}
	for i := range codes {
		codes[i].ID = rows[i].ID
	}
	return nil
}
