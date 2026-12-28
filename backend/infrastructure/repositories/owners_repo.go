package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// OwnersRepo keeps the legal form (bookkeeping_settings), the partners
// and the profit splits (migration 912).
type OwnersRepo struct{ db *gorm.DB }

func NewOwnersRepo(db *gorm.DB) *OwnersRepo { return &OwnersRepo{db: db} }

func (r *OwnersRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("ownersRepo: no transaction in context")
	}
	return tx, nil
}

func (r *OwnersRepo) LegalForm(ctx context.Context) (owners.LegalForm, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var f string
	if err := tx.Raw("SELECT legal_form FROM bookkeeping_settings WHERE tenant_id = ?", tenant.IDFromContext(ctx)).Scan(&f).Error; err != nil {
		return "", fmt.Errorf("ownersRepo.LegalForm: %w", err)
	}
	return owners.LegalForm(f), nil
}

func (r *OwnersRepo) SetLegalForm(ctx context.Context, f owners.LegalForm) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO bookkeeping_settings (tenant_id, legal_form) VALUES (?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET legal_form = EXCLUDED.legal_form`, tenant.IDFromContext(ctx), string(f)).Error; err != nil {
		return fmt.Errorf("ownersRepo.SetLegalForm: %w", err)
	}
	return nil
}

type partnerRow struct {
	ID                   string
	TenantID             string
	Number               int
	Name                 string
	JoinedOn             *time.Time
	LeftOn               *time.Time
	CapitalAccountID     string
	DepositsAccountID    string
	WithdrawalsAccountID string
	ArchivedAt           *time.Time
}

func (p partnerRow) domain() owners.Partner {
	return owners.Partner{ID: p.ID, TenantID: p.TenantID, Number: p.Number, Name: p.Name, JoinedOn: dateOnly(p.JoinedOn), LeftOn: dateOnly(p.LeftOn),
		CapitalAccountID: p.CapitalAccountID, DepositsAccountID: p.DepositsAccountID, WithdrawalsAccountID: p.WithdrawalsAccountID, ArchivedAt: p.ArchivedAt}
}

func dateOnly(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return &d
}

const partnerCols = `id, tenant_id, number, name, joined_on, left_on, capital_account_id, deposits_account_id, withdrawals_account_id, archived_at`

func (r *OwnersRepo) Partners(ctx context.Context) ([]owners.Partner, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []partnerRow
	if err := tx.Raw("SELECT " + partnerCols + " FROM partners ORDER BY number").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ownersRepo.Partners: %w", err)
	}
	out := make([]owners.Partner, len(rows))
	for i, p := range rows {
		out[i] = p.domain()
	}
	return out, nil
}

func (r *OwnersRepo) Partner(ctx context.Context, id string) (owners.Partner, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return owners.Partner{}, err
	}
	var rows []partnerRow
	if err := tx.Raw("SELECT "+partnerCols+" FROM partners WHERE id::text = ?", id).Scan(&rows).Error; err != nil {
		return owners.Partner{}, fmt.Errorf("ownersRepo.Partner: %w", err)
	}
	if len(rows) == 0 {
		return owners.Partner{}, owners.ErrPartnerNotFound
	}
	return rows[0].domain(), nil
}

func (r *OwnersRepo) CreatePartner(ctx context.Context, p *owners.Partner) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Raw(`INSERT INTO partners (tenant_id, number, name, joined_on, left_on, capital_account_id, deposits_account_id, withdrawals_account_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, tenant.IDFromContext(ctx), p.Number, p.Name, p.JoinedOn, p.LeftOn,
		p.CapitalAccountID, p.DepositsAccountID, p.WithdrawalsAccountID).Scan(&p.ID).Error; err != nil {
		return fmt.Errorf("ownersRepo.CreatePartner: %w", err)
	}
	p.TenantID = tenant.IDFromContext(ctx)
	return nil
}

func (r *OwnersRepo) UpdatePartner(ctx context.Context, p owners.Partner) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Exec(`UPDATE partners SET name = ?, joined_on = ?, left_on = ?, archived_at = ?, updated_at = now() WHERE id::text = ?`,
		p.Name, p.JoinedOn, p.LeftOn, p.ArchivedAt, p.ID)
	if res.Error != nil {
		return fmt.Errorf("ownersRepo.UpdatePartner: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return owners.ErrPartnerNotFound
	}
	return nil
}

type shareRow struct {
	PartnerID           string
	LabourFeeMinor      int64
	InterestBasisPoints int
	ShareBasisPoints    int
}

func (r *OwnersRepo) Split(ctx context.Context, yearID string) (owners.Split, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return owners.Split{}, err
	}
	var rows []shareRow
	if err := tx.Raw(`SELECT partner_id, labour_fee_minor, interest_basis_points, share_basis_points
		FROM profit_split_shares WHERE financial_year_id::text = ? ORDER BY position`, yearID).Scan(&rows).Error; err != nil {
		return owners.Split{}, fmt.Errorf("ownersRepo.Split: %w", err)
	}
	out := owners.Split{YearID: yearID}
	for _, s := range rows {
		out.Shares = append(out.Shares, owners.Share(s))
	}
	return out, nil
}

// SetSplit replaces the year's shares.
func (r *OwnersRepo) SetSplit(ctx context.Context, s owners.Split) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`DELETE FROM profit_split_shares WHERE financial_year_id::text = ?`, s.YearID).Error; err != nil {
		return fmt.Errorf("ownersRepo.SetSplit: %w", err)
	}
	for i, sh := range s.Shares {
		if err := tx.Exec(`INSERT INTO profit_split_shares (tenant_id, financial_year_id, partner_id, position, labour_fee_minor, interest_basis_points, share_basis_points)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, tenant.IDFromContext(ctx), s.YearID, sh.PartnerID, i, sh.LabourFeeMinor, sh.InterestBasisPoints, sh.ShareBasisPoints).Error; err != nil {
			return fmt.Errorf("ownersRepo.SetSplit: %w", err)
		}
	}
	return nil
}
