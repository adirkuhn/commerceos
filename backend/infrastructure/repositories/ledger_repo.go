package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type ledgerAccountModel struct {
	ID        string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string `gorm:"type:uuid"`
	Code      string
	Name      string
	Type      string
	Taxonomy  string
	Role      string
	Position  int
	CreatedAt time.Time
}

func (ledgerAccountModel) TableName() string { return "ledger_accounts" }

type chartSetupModel struct {
	TenantID string `gorm:"primaryKey;type:uuid"`
	Scheme   string
	SetUpAt  time.Time
}

func (chartSetupModel) TableName() string { return "chart_setups" }

// LedgerRepo stores ledger accounts and the chart setup; RLS scopes both
// to the tenant in ctx.
type LedgerRepo struct{ db *gorm.DB }

func NewLedgerRepo(db *gorm.DB) *LedgerRepo { return &LedgerRepo{db: db} }

func (r *LedgerRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("ledgerRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *LedgerRepo) List(ctx context.Context) ([]ledger.Account, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []ledgerAccountModel
	if err := tx.Order("position, code").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("ledgerRepo.List: %w", err)
	}
	out := make([]ledger.Account, 0, len(rows))
	for _, m := range rows {
		out = append(out, ledger.Account{
			ID: m.ID, TenantID: m.TenantID, Code: m.Code, Name: m.Name, Type: ledger.Type(m.Type),
			Taxonomy: m.Taxonomy, Role: ledger.Role(m.Role), Position: m.Position,
		})
	}
	return out, nil
}

// CreateAll inserts the accounts and fills in their ids.
func (r *LedgerRepo) CreateAll(ctx context.Context, accounts []ledger.Account) error {
	if len(accounts) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	rows := make([]ledgerAccountModel, len(accounts))
	for i, a := range accounts {
		rows[i] = ledgerAccountModel{
			TenantID: a.TenantID, Code: a.Code, Name: a.Name, Type: string(a.Type),
			Taxonomy: a.Taxonomy, Role: string(a.Role), Position: a.Position, CreatedAt: now,
		}
	}
	if err := tx.CreateInBatches(&rows, 500).Error; err != nil {
		return fmt.Errorf("ledgerRepo.CreateAll: %w", err)
	}
	for i := range accounts {
		accounts[i].ID = rows[i].ID
	}
	return nil
}

// AssignRole gives role to account id, taking it off the account that had
// it (one account per role per shop).
func (r *LedgerRepo) AssignRole(ctx context.Context, role ledger.Role, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec("UPDATE ledger_accounts SET role = '' WHERE role = ? AND id <> ?", string(role), id).Error; err != nil {
		return fmt.Errorf("ledgerRepo.AssignRole: %w", err)
	}
	res := tx.Exec("UPDATE ledger_accounts SET role = ? WHERE id = ?", string(role), id)
	if res.Error != nil {
		return fmt.Errorf("ledgerRepo.AssignRole: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ledger.ErrRoleAccountUnknown
	}
	return nil
}

// AccountsWithLines says which of ids have journal lines.
func (r *LedgerRepo) AccountsWithLines(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var used []string
	if err := tx.Raw("SELECT DISTINCT ledger_account_id::text FROM journal_lines WHERE ledger_account_id IN ?", ids).Scan(&used).Error; err != nil {
		return nil, fmt.Errorf("ledgerRepo.AccountsWithLines: %w", err)
	}
	for _, id := range used {
		out[id] = true
	}
	return out, nil
}

// LedgerSetupRepo is the ledger.SetupRepository side of the same tables.
type LedgerSetupRepo struct{ LedgerRepo }

func NewLedgerSetupRepo(db *gorm.DB) *LedgerSetupRepo { return &LedgerSetupRepo{LedgerRepo{db: db}} }

func (r *LedgerSetupRepo) Get(ctx context.Context) (*ledger.Setup, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []chartSetupModel
	if err := tx.Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("ledgerSetupRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &ledger.Setup{TenantID: rows[0].TenantID, Scheme: rows[0].Scheme, SetUpAt: rows[0].SetUpAt}, nil
}

func (r *LedgerSetupRepo) Save(ctx context.Context, s ledger.Setup) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Create(&chartSetupModel{TenantID: s.TenantID, Scheme: s.Scheme, SetUpAt: s.SetUpAt}).Error; err != nil {
		return fmt.Errorf("ledgerSetupRepo.Save: %w", err)
	}
	return nil
}
