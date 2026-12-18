package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// ── GORM model ───────────────────────────────────────────────────────────────

type supplierModel struct {
	ID                     string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID               string `gorm:"not null;type:uuid"`
	Name                   string `gorm:"not null"`
	Email                  string `gorm:"not null;default:''"`
	Phone                  string `gorm:"not null;default:''"`
	Country                string `gorm:"not null;default:''"`
	LeadTimeDays           *int
	PaymentTermDays        *int
	DefaultLedgerAccountID *string `gorm:"type:uuid"`
	Status                 string  `gorm:"not null;default:'active'"`
	Notes                  string  `gorm:"not null;default:''"`
	Address1               string  `gorm:"column:address_1"`
	Address2               string  `gorm:"column:address_2"`
	Postcode               string
	City                   string
	VATNumber              string `gorm:"column:vat_number"`
	KVKNumber              string `gorm:"column:kvk_number"`
	IBAN                   string `gorm:"column:iban"`
	BIC                    string `gorm:"column:bic"`
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func (supplierModel) TableName() string { return "suppliers" }

// ── SupplierRepo ─────────────────────────────────────────────────────────────

type SupplierRepo struct{ db *gorm.DB }

func NewSupplierRepo(db *gorm.DB) *SupplierRepo { return &SupplierRepo{db: db} }

func (r *SupplierRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("suppliers: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SupplierRepo) Create(ctx context.Context, s *suppliersDomain.Supplier) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := supplierModel{
		TenantID: s.TenantID, Name: s.Name, Email: s.Email, Phone: s.Phone, Country: s.Country,
		LeadTimeDays: s.LeadTimeDays, Status: string(s.Status), Notes: s.Notes,
		PaymentTermDays: s.PaymentTermDays, DefaultLedgerAccountID: s.DefaultLedgerAccountID,
		Address1: s.Details.Address1, Address2: s.Details.Address2, Postcode: s.Details.Postcode, City: s.Details.City,
		VATNumber: s.Details.VATNumber, KVKNumber: s.Details.KVKNumber, IBAN: s.Details.IBAN, BIC: s.Details.BIC,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
	if err := tx.Create(&m).Error; err != nil {
		if isCategoryNotCost(err) {
			return suppliersDomain.ErrCategoryNotCost
		}
		return fmt.Errorf("supplierRepo.Create: %w", err)
	}
	s.ID = m.ID
	return nil
}

func (r *SupplierRepo) FindByID(ctx context.Context, id string) (*suppliersDomain.Supplier, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m supplierModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, suppliersDomain.ErrSupplierNotFound
		}
		return nil, fmt.Errorf("supplierRepo.FindByID: %w", err)
	}
	return toSupplierDomain(m), nil
}

// normalizedNameSQL lower-cases, strips periods/commas (AI-extracted text
// and manually-typed names disagree on trailing punctuation for legal
// suffixes like "Lda."/"Lda", "Ltd."/"Ltd"), and collapses whitespace runs
// -- without touching letters, so accented characters (e.g. "ç") survive.
const normalizedNameSQL = `TRIM(REGEXP_REPLACE(REGEXP_REPLACE(LOWER(%s), '[.,]', '', 'g'), '\s+', ' ', 'g'))`

func (r *SupplierRepo) FindByName(ctx context.Context, name string) (*suppliersDomain.Supplier, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m supplierModel
	where := fmt.Sprintf(normalizedNameSQL, "name") + " = " + fmt.Sprintf(normalizedNameSQL, "?")
	if err := tx.Where(where, name).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, suppliersDomain.ErrSupplierNotFound
		}
		return nil, fmt.Errorf("supplierRepo.FindByName: %w", err)
	}
	return toSupplierDomain(m), nil
}

func (r *SupplierRepo) List(ctx context.Context) ([]suppliersDomain.Supplier, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []supplierModel
	if err := ownTenant(ctx, tx).Order("name asc").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("supplierRepo.List: %w", err)
	}
	out := make([]suppliersDomain.Supplier, len(rows))
	for i, row := range rows {
		out[i] = *toSupplierDomain(row)
	}
	return out, nil
}

func (r *SupplierRepo) Search(ctx context.Context, query string, limit int) ([]suppliersDomain.Supplier, error) {
	if query == "" {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	pattern := "%" + query + "%"
	var rows []supplierModel
	err = ownTenant(ctx, tx).Where(
		"unaccent(name) ILIKE unaccent(?) OR similarity(immutable_unaccent(name), immutable_unaccent(?)) > ?",
		pattern, query, fuzzySearchSimilarityThreshold,
	).Clauses(clause.OrderBy{
		Expression: clause.Expr{
			SQL:  "similarity(immutable_unaccent(name), immutable_unaccent(?)) DESC, name asc",
			Vars: []interface{}{query},
		},
	}).Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("supplierRepo.Search: %w", err)
	}
	out := make([]suppliersDomain.Supplier, len(rows))
	for i, row := range rows {
		out[i] = *toSupplierDomain(row)
	}
	return out, nil
}

func (r *SupplierRepo) Update(ctx context.Context, s *suppliersDomain.Supplier) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&supplierModel{}).Where("id = ?", s.ID).
		Updates(map[string]any{
			"name":                      s.Name,
			"email":                     s.Email,
			"phone":                     s.Phone,
			"country":                   s.Country,
			"lead_time_days":            s.LeadTimeDays,
			"payment_term_days":         s.PaymentTermDays,
			"default_ledger_account_id": s.DefaultLedgerAccountID,
			"status":                    string(s.Status),
			"notes":                     s.Notes,
			"address_1":                 s.Details.Address1,
			"address_2":                 s.Details.Address2,
			"postcode":                  s.Details.Postcode,
			"city":                      s.Details.City,
			"vat_number":                s.Details.VATNumber,
			"kvk_number":                s.Details.KVKNumber,
			"iban":                      s.Details.IBAN,
			"bic":                       s.Details.BIC,
			"updated_at":                s.UpdatedAt,
		}).Error; err != nil {
		if isCategoryNotCost(err) {
			return suppliersDomain.ErrCategoryNotCost
		}
		return fmt.Errorf("supplierRepo.Update: %w", err)
	}
	return nil
}

func (r *SupplierRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	// The ids sources gave it go with it (no foreign key holds them).
	if err := tx.Exec("DELETE FROM external_refs WHERE entity = 'supplier' AND entity_id = ?", id).Error; err != nil {
		return fmt.Errorf("supplierRepo.Delete: %w", err)
	}
	if err := tx.Where("id = ?", id).Delete(&supplierModel{}).Error; err != nil {
		return fmt.Errorf("supplierRepo.Delete: %w", err)
	}
	return nil
}

func toSupplierDomain(m supplierModel) *suppliersDomain.Supplier {
	return &suppliersDomain.Supplier{
		ID: m.ID, TenantID: m.TenantID, Name: m.Name, Email: m.Email, Phone: m.Phone, Country: m.Country,
		LeadTimeDays: m.LeadTimeDays, Status: suppliersDomain.SupplierStatus(m.Status), Notes: m.Notes,
		PaymentTermDays: m.PaymentTermDays, DefaultLedgerAccountID: m.DefaultLedgerAccountID,
		Details: suppliersDomain.Details{
			Address1: m.Address1, Address2: m.Address2, Postcode: m.Postcode, City: m.City,
			VATNumber: m.VATNumber, KVKNumber: m.KVKNumber, IBAN: m.IBAN, BIC: m.BIC,
		},
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// isCategoryNotCost reports the database refusing a category that is not
// a cost account (the supplier_default_category_is_cost trigger).
func isCategoryNotCost(err error) bool {
	return strings.Contains(err.Error(), "LINE_CATEGORY_NOT_COST")
}
