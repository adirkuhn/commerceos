package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// IncomeTaxRepo keeps the partners' fiscal corrections per financial year
// (income_tax_corrections, migration 913).
type IncomeTaxRepo struct{ db *gorm.DB }

func NewIncomeTaxRepo(db *gorm.DB) *IncomeTaxRepo { return &IncomeTaxRepo{db: db} }

func (r *IncomeTaxRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("incomeTaxRepo: no transaction in context")
	}
	return tx, nil
}

type correctionRow struct {
	PartnerID   string
	Description string
	AmountMinor int64
}

func (r *IncomeTaxRepo) Corrections(ctx context.Context, yearID string) (map[string][]incometax.Correction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []correctionRow
	if err := tx.Raw(`SELECT partner_id::text AS partner_id, description, amount_minor FROM income_tax_corrections
		WHERE financial_year_id::text = ? ORDER BY partner_id, position`, yearID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomeTaxRepo.Corrections: %w", err)
	}
	out := map[string][]incometax.Correction{}
	for _, row := range rows {
		out[row.PartnerID] = append(out[row.PartnerID], incometax.Correction{Description: row.Description, AmountMinor: row.AmountMinor})
	}
	return out, nil
}

func (r *IncomeTaxRepo) SetCorrections(ctx context.Context, yearID, partnerID string, cs []incometax.Correction) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`DELETE FROM income_tax_corrections WHERE financial_year_id::text = ? AND partner_id::text = ?`, yearID, partnerID).Error; err != nil {
		return fmt.Errorf("incomeTaxRepo.SetCorrections: %w", err)
	}
	for i, c := range cs {
		if err := tx.Exec(`INSERT INTO income_tax_corrections (tenant_id, financial_year_id, partner_id, position, description, amount_minor)
			VALUES (?, ?, ?, ?, ?, ?)`, tenant.IDFromContext(ctx), yearID, partnerID, i, c.Description, c.AmountMinor).Error; err != nil {
			return fmt.Errorf("incomeTaxRepo.SetCorrections: %w", err)
		}
	}
	return nil
}
