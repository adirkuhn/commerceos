package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

// ledgerAccountRef is one column that names a ledger account, and what a
// merge (ledger.MergePlan) does with its rows: block says, as SQL on the
// row (alias x), when a row is a booking, a payment or an issued document
// that keeps the account ("TRUE": always); the other rows re-point to the
// kept account. where narrows the table to rows about ledger accounts.
type ledgerAccountRef struct {
	ref           string
	table, column string
	where         string
	block         string
	// foreignKey: the column references ledger_accounts (and counts as
	// usage: Usage); every such foreign key is listed here (the
	// integration test TestLedgerMerge_EveryForeignKeyIsHandled).
	foreignKey bool
}

const alwaysBlocks = "TRUE"

// ledgerAccountRefs is every reference to a ledger account; the journal
// first (Usage: an account with lines is booked).
var ledgerAccountRefs = []ledgerAccountRef{
	{ref: "journal_lines", table: "journal_lines", column: "ledger_account_id", block: alwaysBlocks, foreignKey: true},
	{ref: "order_lines", table: "sales_order_line_items", column: "ledger_account_id", foreignKey: true},
	{ref: "quote_lines", table: "quote_lines", column: "ledger_account_id", foreignKey: true},
	{ref: "invoice_lines", table: "invoice_lines", column: "ledger_account_id", foreignKey: true,
		block: "EXISTS (SELECT 1 FROM invoices d WHERE d.id = x.invoice_id AND d.status <> 'draft')"},
	{ref: "invoice_payments", table: "invoice_payments", column: "ledger_account_id", block: alwaysBlocks, foreignKey: true},
	{ref: "recurring_invoice_lines", table: "recurring_invoice_lines", column: "ledger_account_id", foreignKey: true},
	{ref: "incoming_lines", table: "incoming_document_lines", column: "ledger_account_id", foreignKey: true,
		block: "EXISTS (SELECT 1 FROM incoming_documents d WHERE d.id = x.document_id AND d.status <> 'draft')"},
	{ref: "incoming_payments", table: "incoming_document_payments", column: "ledger_account_id", block: alwaysBlocks, foreignKey: true},
	{ref: "supplier_memories", table: "supplier_memories", column: "ledger_account_id", foreignKey: true},
	{ref: ledger.RefBankAccounts, table: "financial_accounts", column: "ledger_account_id", foreignKey: true},
	{ref: "bank_rules", table: "bank_rules", column: "ledger_account_id", foreignKey: true},
	{ref: "bank_allocations", table: "bank_allocations", column: "ledger_account_id", block: alwaysBlocks, foreignKey: true},
	{ref: "supplier_defaults", table: "suppliers", column: "default_ledger_account_id", foreignKey: true},
	{ref: "asset_accounts", table: "fixed_assets", column: "asset_account_id", foreignKey: true},
	{ref: "asset_depreciation_accounts", table: "fixed_assets", column: "depreciation_account_id", foreignKey: true},
	{ref: "asset_expense_accounts", table: "fixed_assets", column: "expense_account_id", foreignKey: true},
	{ref: "asset_proceeds_accounts", table: "fixed_assets", column: "proceeds_account_id", foreignKey: true},
	{ref: "vat_codes", table: "vat_codes", column: "revenue_account_id", foreignKey: true},
	// A partner's equity accounts are theirs: merging one away is refused
	// (merging another account into it is fine).
	{ref: "partner_capital_accounts", table: "partners", column: "capital_account_id", block: alwaysBlocks, foreignKey: true},
	{ref: "partner_deposits_accounts", table: "partners", column: "deposits_account_id", block: alwaysBlocks, foreignKey: true},
	{ref: "partner_withdrawals_accounts", table: "partners", column: "withdrawals_account_id", block: alwaysBlocks, foreignKey: true},
	// What a bookkeeping import's account became here (no foreign key):
	// moved, so the import run again finds the kept account.
	{ref: "import_links", table: "moneybird_import_links", column: "target_id", where: "x.kind = 'ledger_account'"},
}

// LedgerAccountRefColumns is every column a merge handles, as
// "table.column" (for the test that every foreign key is handled).
func LedgerAccountRefColumns() []string {
	out := make([]string, 0, len(ledgerAccountRefs))
	for _, r := range ledgerAccountRefs {
		if r.foreignKey {
			out = append(out, r.table+"."+r.column)
		}
	}
	return out
}

// mergeCountCap bounds the rows counted per kind of reference: the plan
// shows how many move, and a booked account may have many lines.
const mergeCountCap = 10000

func (r ledgerAccountRef) match(param string) string {
	cond := fmt.Sprintf("x.%s = @%s", r.column, param)
	if r.column == "target_id" {
		cond = fmt.Sprintf("x.%s = CAST(@%s AS text)", r.column, param)
	}
	if r.where != "" {
		cond += " AND " + r.where
	}
	return cond
}

func (r ledgerAccountRef) blockSQL() string {
	if r.block == "" {
		return "FALSE"
	}
	return r.block
}

// mergePlanSQL counts, per kind of reference to @from (through the
// column's index), the rows that block and all rows; the last row says
// whether a bank account is booked on @into.
var mergePlanSQL = func() string {
	parts := make([]string, 0, len(ledgerAccountRefs)+1)
	for _, r := range ledgerAccountRefs {
		parts = append(parts, fmt.Sprintf(
			"SELECT '%s' AS ref, count(*) FILTER (WHERE s.b) AS blocks, count(*) AS total FROM (SELECT (%s) AS b FROM %s x WHERE %s LIMIT %d) s",
			r.ref, r.blockSQL(), r.table, r.match("from"), mergeCountCap))
	}
	parts = append(parts, "SELECT '' AS ref, 0 AS blocks, count(*) AS total FROM (SELECT 1 FROM financial_accounts x WHERE x.ledger_account_id = @into LIMIT 1) s")
	return strings.Join(parts, " UNION ALL ")
}()

// ReferencesForMerge is what refers to the account fromID, per kind (kinds
// without rows left out), and whether a bank account is booked on intoID.
func (r *LedgerRepo) ReferencesForMerge(ctx context.Context, fromID, intoID string) ([]ledger.MergeUse, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, false, err
	}
	var rows []struct {
		Ref    string
		Blocks int
		Total  int
	}
	if err := tx.Raw(mergePlanSQL, map[string]any{"from": fromID, "into": intoID}).Scan(&rows).Error; err != nil {
		return nil, false, fmt.Errorf("ledgerRepo.MergePlan: %w", err)
	}
	var uses []ledger.MergeUse
	intoBank := false
	for _, row := range rows {
		switch {
		case row.Ref == "":
			intoBank = row.Total > 0
		case row.Total > 0:
			uses = append(uses, ledger.MergeUse{Ref: row.Ref, Moves: row.Total - row.Blocks, Blocks: row.Blocks})
		}
	}
	return uses, intoBank, nil
}

// Merge re-points every reference to fromID that is not a booking, a
// payment or an issued document to intoID, one UPDATE per column, and
// deletes fromID; what moved, per kind. A reference that blocks (also
// one that came in meanwhile) keeps fromID, so the delete fails:
// ledger.ErrMergeAccountUsed.
func (r *LedgerRepo) Merge(ctx context.Context, fromID, intoID string) ([]ledger.MergeUse, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	args := map[string]any{"from": fromID, "into": intoID}
	var moved []ledger.MergeUse
	for _, ref := range ledgerAccountRefs {
		if ref.block == alwaysBlocks {
			continue
		}
		to := "@into"
		if ref.column == "target_id" {
			to = "CAST(@into AS text)"
		}
		where := ref.match("from")
		if ref.block != "" {
			where += " AND NOT (" + ref.block + ")"
		}
		res := tx.Exec(fmt.Sprintf("UPDATE %s AS x SET %s = %s WHERE %s", ref.table, ref.column, to, where), args)
		if res.Error != nil {
			return nil, mergeErr("ledgerRepo.Merge: "+ref.ref, res.Error)
		}
		if res.RowsAffected > 0 {
			moved = append(moved, ledger.MergeUse{Ref: ref.ref, Moves: int(res.RowsAffected)})
		}
	}
	res := tx.Exec("DELETE FROM ledger_accounts WHERE id = @from", args)
	if res.Error != nil {
		return nil, mergeErr("ledgerRepo.Merge: delete", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ledger.ErrAccountNotFound
	}
	return moved, nil
}

func mergeErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23503":
			return ledger.ErrMergeAccountUsed
		case pgErr.Code == "23505" && pgErr.ConstraintName == "financial_accounts_ledger_idx":
			return ledger.ErrMergeBothBankAccounts
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}
