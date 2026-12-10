package repositories

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ChartResetRepo reads what resetting a shop's chart would undo, and
// does it (appbookkeeping.ChartResetStore). RLS scopes it to the tenant
// in ctx; Reset runs in the caller's transaction.
type ChartResetRepo struct{ LedgerRepo }

func NewChartResetRepo(db *gorm.DB) *ChartResetRepo { return &ChartResetRepo{LedgerRepo{db: db}} }

// setupLinks are the references to accounts a chart setup makes itself
// (or posting does): a reset clears them instead of being blocked.
var setupLinks = map[string]bool{"journal_lines": true, "vat_codes": true, "financial_accounts": true}

// inUseSQL names each table, other than setupLinks, that points at an
// account: one probe per column, through the index on it (328).
var inUseSQL = func() string {
	var parts []string
	for _, ref := range accountRefs {
		if setupLinks[ref[0]] {
			continue
		}
		parts = append(parts, fmt.Sprintf("SELECT '%s' AS t WHERE EXISTS (SELECT 1 FROM %s WHERE %s IS NOT NULL)", ref[0], ref[0], ref[1]))
	}
	return strings.Join(parts, " UNION ")
}()

// ownEntryExistsSQL: an entry posting did not make from a document.
// Other kinds go through journal_entries_own_idx; reversals through
// journal_entries_reverses_idx, each checked against what it reverses.
const ownEntryExistsSQL = `EXISTS (SELECT 1 FROM journal_entries e WHERE e.tenant_id = ? AND e.kind NOT IN ('auto', 'reversal'))
	OR EXISTS (SELECT 1 FROM journal_entries e JOIN journal_entries o ON o.id = e.reverses_entry_id
		WHERE e.tenant_id = ? AND e.reverses_entry_id IS NOT NULL AND o.kind <> 'auto')`

func (r *ChartResetRepo) ChartState(ctx context.Context) (ledger.ResetState, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return ledger.ResetState{}, err
	}
	tid := tenant.IDFromContext(ctx)
	var row struct {
		Imported, OwnEntries, VATFiled, YearClosed bool
	}
	if err := tx.Raw(`SELECT
		EXISTS (SELECT 1 FROM moneybird_import_links) AS imported,
		(` + ownEntryExistsSQL + `) AS own_entries,
		(EXISTS (SELECT 1 FROM vat_periods WHERE filed_at IS NOT NULL) OR EXISTS (SELECT 1 FROM vat_corrections)
			OR EXISTS (SELECT 1 FROM oss_returns)) AS vat_filed,
		EXISTS (SELECT 1 FROM financial_years WHERE closed_at IS NOT NULL) AS year_closed`, tid, tid).Scan(&row).Error; err != nil {
		return ledger.ResetState{}, fmt.Errorf("chartResetRepo.ChartState: %w", err)
	}
	var inUse []string
	if err := tx.Raw(inUseSQL + " ORDER BY t").Scan(&inUse).Error; err != nil {
		return ledger.ResetState{}, fmt.Errorf("chartResetRepo.ChartState in use: %w", err)
	}
	return ledger.ResetState{Imported: row.Imported, OwnEntries: row.OwnEntries, VATFiled: row.VATFiled,
		YearClosed: row.YearClosed, InUse: inUse}, nil
}

// Reset removes the chart. The journal's append-only guard lets the
// deletes through for this shop only, for this transaction only
// (app.journal_reset, migration 331). Callers check ResetState first.
func (r *ChartResetRepo) Reset(ctx context.Context) (appbookkeeping.ResetCounts, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return appbookkeeping.ResetCounts{}, err
	}
	tid := tenant.IDFromContext(ctx)
	var n appbookkeeping.ResetCounts
	steps := []struct {
		name  string
		sql   string
		count *int
	}{
		{"lock", `SELECT pg_advisory_xact_lock(hashtextextended('chart:' || ?, 0))`, nil},
		{"guard", `SELECT set_config('app.journal_reset', ?, true)`, nil},
		{"lines", `DELETE FROM journal_lines WHERE tenant_id = ?`, nil},
		{"reversals", `DELETE FROM journal_entries WHERE tenant_id = ? AND kind = 'reversal'`, &n.Entries},
		{"entries", `DELETE FROM journal_entries WHERE tenant_id = ?`, &n.Entries},
		{"guard off", `SELECT set_config('app.journal_reset', '', true) WHERE ? <> ''`, nil},
		{"checks", `DELETE FROM posting_checks WHERE tenant_id = ?`, nil},
		{"problems", `DELETE FROM posting_problems WHERE tenant_id = ?`, nil},
		{"vat codes", `UPDATE vat_codes SET revenue_account_id = NULL WHERE tenant_id = ? AND revenue_account_id IS NOT NULL`, nil},
		{"financial accounts", `UPDATE financial_accounts SET ledger_account_id = NULL WHERE tenant_id = ? AND ledger_account_id IS NOT NULL`, nil},
		{"accounts", `DELETE FROM ledger_accounts WHERE tenant_id = ?`, &n.Accounts},
		{"setup", `DELETE FROM chart_setups WHERE tenant_id = ?`, nil},
	}
	for _, s := range steps {
		res := tx.Exec(s.sql, tid)
		if res.Error != nil {
			return appbookkeeping.ResetCounts{}, fmt.Errorf("chartResetRepo.Reset %s: %w", s.name, res.Error)
		}
		if s.count != nil {
			*s.count += int(res.RowsAffected)
		}
	}
	return n, nil
}
