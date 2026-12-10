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
	Country         *string
	// RevenueAccountID is written by SetRevenueAccounts only.
	RevenueAccountID *string `gorm:"->"`
	CreatedAt        time.Time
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
	if err := ownTenant(ctx, tx).Order("position, name").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("vatCodeRepo.List: %w", err)
	}
	out := make([]vat.Code, 0, len(rows))
	for _, m := range rows {
		out = append(out, vat.Code{
			ID: m.ID, TenantID: m.TenantID, Key: m.Key, Name: m.Name, Kind: vat.Kind(m.Kind),
			RateBasisPoints: m.RateBasisPoints, Boxes: m.Boxes.V, Active: m.Active, Position: m.Position, IsDefault: m.IsDefault,
			Country: derefString(m.Country), RevenueAccountID: m.RevenueAccountID,
		})
	}
	return out, nil
}

// SetRevenueAccounts gives codes their revenue account (account id by
// code id; "" takes it away). A sales code only, and an account of the
// shop's chart: the foreign key refuses any other.
func (r *VATCodeRepo) SetRevenueAccounts(ctx context.Context, accounts map[string]string) error {
	if len(accounts) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	for codeID, accountID := range accounts {
		var value any
		if accountID != "" {
			value = accountID
		}
		res := tx.Exec(`UPDATE vat_codes SET revenue_account_id = ? WHERE id = ? AND kind = 'sales'`, value, codeID)
		if res.Error != nil {
			return fmt.Errorf("vatCodeRepo.SetRevenueAccounts: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return vat.ErrCodeNotFound
		}
	}
	return nil
}

// SetDefault makes id the shop's one default sales code; "" leaves the
// shop without one. The old mark goes first: one default per shop is a
// unique index.
func (r *VATCodeRepo) SetDefault(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE vat_codes SET is_default = FALSE WHERE is_default`).Error; err != nil {
		return fmt.Errorf("vatCodeRepo.SetDefault: %w", err)
	}
	if id == "" {
		return nil
	}
	res := tx.Exec(`UPDATE vat_codes SET is_default = TRUE WHERE id = ? AND kind = 'sales'`, id)
	if res.Error != nil {
		return fmt.Errorf("vatCodeRepo.SetDefault: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return vat.ErrCodeNotFound
	}
	return nil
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
		if c.Country != "" {
			country := c.Country
			rows[i].Country = &country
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

// SetRate changes an OSS code's rate. A code already posted keeps its rate
// for what it booked: it is retired (its key freed, made inactive) and a
// new code with the key takes the new rate. It returns the code now
// carrying the key.
func (r *VATCodeRepo) SetRate(ctx context.Context, id string, rate int) (vat.Code, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return vat.Code{}, err
	}
	var m vatCodeModel
	if err := tx.Where("id = ? AND country IS NOT NULL", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return vat.Code{}, vat.ErrCodeNotFound
		}
		return vat.Code{}, fmt.Errorf("vatCodeRepo.SetRate: %w", err)
	}
	var used bool
	if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM journal_lines WHERE vat_code_id = ?)`, id).Scan(&used).Error; err != nil {
		return vat.Code{}, fmt.Errorf("vatCodeRepo.SetRate: %w", err)
	}
	name := vat.OSSName(derefString(m.Country), rate)
	if !used {
		if err := tx.Model(&vatCodeModel{}).Where("id = ?", id).Updates(map[string]any{"rate_basis_points": rate, "name": name}).Error; err != nil {
			return vat.Code{}, fmt.Errorf("vatCodeRepo.SetRate: %w", err)
		}
		m.RateBasisPoints, m.Name = rate, name
	} else {
		retired := m.Key + "@" + m.ID
		if err := tx.Model(&vatCodeModel{}).Where("id = ?", id).Updates(map[string]any{"key": retired, "active": false}).Error; err != nil {
			return vat.Code{}, fmt.Errorf("vatCodeRepo.SetRate: %w", err)
		}
		m = vatCodeModel{TenantID: m.TenantID, Key: m.Key, Name: name, Kind: m.Kind, RateBasisPoints: rate, Boxes: m.Boxes,
			Active: true, Position: m.Position, Country: m.Country, CreatedAt: time.Now().UTC()}
		if err := tx.Create(&m).Error; err != nil {
			return vat.Code{}, fmt.Errorf("vatCodeRepo.SetRate: %w", err)
		}
	}
	return vat.Code{ID: m.ID, TenantID: m.TenantID, Key: m.Key, Name: m.Name, Kind: vat.Kind(m.Kind), RateBasisPoints: m.RateBasisPoints,
		Boxes: m.Boxes.V, Active: m.Active, Position: m.Position, Country: derefString(m.Country)}, nil
}
