package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type ledgerAccountModel struct {
	ID         string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID   string `gorm:"type:uuid"`
	Code       string
	Name       string
	Type       string
	Taxonomy   string
	Role       string
	Position   int
	ArchivedAt *time.Time
	CreatedAt  time.Time
}

func (ledgerAccountModel) TableName() string { return "ledger_accounts" }

type chartSetupModel struct {
	TenantID string `gorm:"primaryKey;type:uuid"`
	Scheme   string
	SetUpAt  time.Time
	// ConfirmedAt is nil while posting is held (ledger.Setup.Held).
	ConfirmedAt *time.Time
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
		out = append(out, m.toDomain())
	}
	return out, nil
}

func (m ledgerAccountModel) toDomain() ledger.Account {
	return ledger.Account{
		ID: m.ID, TenantID: m.TenantID, Code: m.Code, Name: m.Name, Type: ledger.Type(m.Type),
		Taxonomy: m.Taxonomy, Role: ledger.Role(m.Role), Position: m.Position, ArchivedAt: m.ArchivedAt,
	}
}

// Get is one account; ledger.ErrAccountNotFound when the shop has none
// with id.
func (r *LedgerRepo) Get(ctx context.Context, id string) (ledger.Account, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return ledger.Account{}, err
	}
	var rows []ledgerAccountModel
	if err := tx.Where("id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return ledger.Account{}, fmt.Errorf("ledgerRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return ledger.Account{}, ledger.ErrAccountNotFound
	}
	return rows[0].toDomain(), nil
}

// Update saves an account's number, name and type.
func (r *LedgerRepo) Update(ctx context.Context, a ledger.Account) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Exec("UPDATE ledger_accounts SET code = ?, name = ?, type = ? WHERE id = ?", a.Code, a.Name, string(a.Type), a.ID)
	if res.Error != nil {
		return ledgerWriteErr("ledgerRepo.Update", res.Error)
	}
	if res.RowsAffected == 0 {
		return ledger.ErrAccountNotFound
	}
	return nil
}

// SetArchived archives the account at at, or restores it with nil.
func (r *LedgerRepo) SetArchived(ctx context.Context, id string, at *time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Exec("UPDATE ledger_accounts SET archived_at = ? WHERE id = ?", at, id)
	if res.Error != nil {
		return fmt.Errorf("ledgerRepo.SetArchived: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ledger.ErrAccountNotFound
	}
	return nil
}

// Delete removes an unused account, and the import's note of what it
// came from so an import run again brings it back.
func (r *LedgerRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Exec("DELETE FROM ledger_accounts WHERE id = ?", id)
	if res.Error != nil {
		return ledgerWriteErr("ledgerRepo.Delete", res.Error)
	}
	if res.RowsAffected == 0 {
		return ledger.ErrAccountNotFound
	}
	if err := tx.Exec("DELETE FROM moneybird_import_links WHERE kind = 'ledger_account' AND target_id = ?", id).Error; err != nil {
		return fmt.Errorf("ledgerRepo.Delete: links: %w", err)
	}
	return nil
}

// accountRefs is every column that refers to a ledger account; the first
// is the journal (an account with lines is booked).
var accountRefs = [][2]string{
	{"journal_lines", "ledger_account_id"},
	{"sales_order_line_items", "ledger_account_id"},
	{"quote_lines", "ledger_account_id"},
	{"invoice_lines", "ledger_account_id"},
	{"invoice_payments", "ledger_account_id"},
	{"recurring_invoice_lines", "ledger_account_id"},
	{"incoming_document_lines", "ledger_account_id"},
	{"incoming_document_payments", "ledger_account_id"},
	{"supplier_memories", "ledger_account_id"},
	{"financial_accounts", "ledger_account_id"},
	{"bank_rules", "ledger_account_id"},
	{"bank_allocations", "ledger_account_id"},
	{"suppliers", "default_ledger_account_id"},
	{"fixed_assets", "asset_account_id"},
	{"fixed_assets", "depreciation_account_id"},
	{"fixed_assets", "expense_account_id"},
	{"fixed_assets", "proceeds_account_id"},
	{"vat_codes", "revenue_account_id"},
}

// usageSQL is one semi-join per referring column: each is planned on its
// own, so a big table is probed through its index per account and a
// small one is hashed. (A correlated EXISTS per column in the select list
// is planned from the column's most common value and scans the table per
// account.)
var usageSQL = func() string {
	parts := make([]string, len(accountRefs))
	for i, ref := range accountRefs {
		parts[i] = fmt.Sprintf("SELECT a.id::text AS id, %d AS ref FROM ledger_accounts a WHERE a.id IN @ids AND EXISTS (SELECT 1 FROM %s x WHERE x.%s = a.id)", i, ref[0], ref[1])
	}
	return strings.Join(parts, " UNION ALL ")
}()

// Usage says, per account of ids, what refers to it; accounts nothing
// refers to are left out.
func (r *LedgerRepo) Usage(ctx context.Context, ids []string) (map[string]ledger.Usage, error) {
	out := map[string]ledger.Usage{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID  string
		Ref int
	}
	if err := tx.Raw(usageSQL, map[string]any{"ids": ids}).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ledgerRepo.Usage: %w", err)
	}
	for _, row := range rows {
		u := out[row.ID]
		u.Used = true
		if row.Ref == 0 {
			u.Booked = true
		}
		out[row.ID] = u
	}
	return out, nil
}

func ledgerWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23505" && pgErr.ConstraintName == "ledger_accounts_tenant_code_idx":
			return ledger.ErrAccountCodeTaken
		case pgErr.Code == "23503":
			return ledger.ErrAccountInUse
		}
	}
	return fmt.Errorf("%s: %w", op, err)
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
		return ledgerWriteErr("ledgerRepo.CreateAll", err)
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

// ownLinesSQL selects the accounts of @ids with a journal line from an
// entry posting did not make from a document: by hand, opening balances,
// imports, year closing (journal_entries_own_idx), and reversals of
// those (journal_entries_reverses_idx). Two plain semi-joins, so each
// side is planned from its own index: the shop's own entries are few,
// its posted ones many.
const ownLinesSQL = `SELECT a.id::text FROM ledger_accounts a WHERE a.id IN @ids AND (
	EXISTS (SELECT 1 FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
		WHERE e.tenant_id = a.tenant_id AND e.kind NOT IN ('auto', 'reversal') AND l.ledger_account_id = a.id)
	OR EXISTS (SELECT 1 FROM journal_entries e JOIN journal_entries o ON o.id = e.reverses_entry_id
		JOIN journal_lines l ON l.entry_id = e.id
		WHERE e.tenant_id = a.tenant_id AND e.reverses_entry_id IS NOT NULL AND o.kind <> 'auto' AND l.ledger_account_id = a.id))`

// AccountsWithOwnLines says which of ids have journal lines from entries
// of the shop's own (ownLinesSQL).
func (r *LedgerRepo) AccountsWithOwnLines(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var used []string
	if err := tx.Raw(ownLinesSQL, map[string]any{"ids": ids}).Scan(&used).Error; err != nil {
		return nil, fmt.Errorf("ledgerRepo.AccountsWithOwnLines: %w", err)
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
	return &ledger.Setup{TenantID: rows[0].TenantID, Scheme: rows[0].Scheme, SetUpAt: rows[0].SetUpAt, Held: rows[0].ConfirmedAt == nil}, nil
}

func (r *LedgerSetupRepo) Save(ctx context.Context, s ledger.Setup) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := chartSetupModel{TenantID: s.TenantID, Scheme: s.Scheme, SetUpAt: s.SetUpAt}
	if !s.Held {
		at := s.SetUpAt
		m.ConfirmedAt = &at
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("ledgerSetupRepo.Save: %w", err)
	}
	return nil
}

// Confirm ends the hold on posting; ledger.ErrNotSetUp without a chart,
// ledger.ErrChartConfirmed when it was not held.
func (r *LedgerSetupRepo) Confirm(ctx context.Context, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Exec(`UPDATE chart_setups SET confirmed_at = ? WHERE confirmed_at IS NULL`, at)
	if res.Error != nil {
		return fmt.Errorf("ledgerSetupRepo.Confirm: %w", res.Error)
	}
	if res.RowsAffected == 1 {
		return nil
	}
	s, err := r.Get(ctx)
	if err != nil {
		return err
	}
	if s == nil {
		return ledger.ErrNotSetUp
	}
	return ledger.ErrChartConfirmed
}
