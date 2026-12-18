//go:build integration

package repositories_test

import (
	"context"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Every foreign key to ledger_accounts must be one a merge handles
// (re-points its rows or lets them block the merge): a column added later
// and forgotten would keep the account (the delete fails) or, with
// ON DELETE CASCADE / SET NULL, silently lose its setting.
func TestLedgerMerge_EveryForeignKeyIsHandled(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	var fks []string
	require.NoError(t, db.Raw(`
		SELECT c.conrelid::regclass::text || '.' || a.attname
		FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid
		  AND a.attnum = c.conkey[array_position(c.confkey, (SELECT attnum FROM pg_attribute WHERE attrelid = 'ledger_accounts'::regclass AND attname = 'id'))]
		WHERE c.contype = 'f' AND c.confrelid = 'ledger_accounts'::regclass`).Scan(&fks).Error)
	require.NotEmpty(t, fks)
	handled := repositories.LedgerAccountRefColumns()
	sort.Strings(fks)
	sort.Strings(handled)
	assert.Equal(t, fks, handled, "every foreign key to ledger_accounts is re-pointed or blocks a merge (ledgerAccountRefs)")
}

type mergeFixture struct {
	keep, dup, supplier, draftDoc string
}

func seedMergeFixture(t *testing.T, ctx context.Context, tid string) mergeFixture {
	t.Helper()
	var f mergeFixture
	add := func(code, name string) string {
		var id string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position) VALUES (?, ?, ?, 'expenses', 1) RETURNING id`,
			tid, code, name).Scan(&id).Error)
		return id
	}
	f.keep, f.dup = add("4500", "Office costs"), add("4510", "office costs")
	require.NoError(t, tx(ctx).Raw(`INSERT INTO suppliers (tenant_id, name, default_ledger_account_id) VALUES (?, 'Example Supplier B.V.', ?) RETURNING id`,
		tid, f.dup).Scan(&f.supplier).Error)
	require.NoError(t, tx(ctx).Exec(`INSERT INTO supplier_memories (tenant_id, supplier_id, kind, description_key, ledger_account_id) VALUES (?, ?, 'receipt', 'paper', ?)`,
		tid, f.supplier, f.dup).Error)
	require.NoError(t, tx(ctx).Exec(`INSERT INTO bank_rules (tenant_id, name, description_contains, ledger_account_id) VALUES (?, 'Paper', 'paper', ?)`, tid, f.dup).Error)
	require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id) VALUES (?, '1', 'ledger_account', '7', ?)`,
		tid, f.dup).Error)
	require.NoError(t, tx(ctx).Raw(`INSERT INTO incoming_documents (tenant_id, kind, currency) VALUES (?, 'receipt', 'EUR') RETURNING id`, tid).Scan(&f.draftDoc).Error)
	require.NoError(t, tx(ctx).Exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, quantity_milli, unit_price_minor, ledger_account_id) VALUES (?, ?, 0, 1000, 500, ?)`,
		tid, f.draftDoc, f.dup).Error)
	return f
}

func TestLedgerRepo_MergeRepointsSettingsAndDeletes(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		f := seedMergeFixture(t, ctx, tid)

		uses, intoBank, err := repo.ReferencesForMerge(ctx, f.dup, f.keep)
		require.NoError(t, err)
		assert.False(t, intoBank)
		assert.ElementsMatch(t, []ledger.MergeUse{
			{Ref: "supplier_defaults", Moves: 1}, {Ref: "supplier_memories", Moves: 1}, {Ref: "bank_rules", Moves: 1},
			{Ref: "import_links", Moves: 1}, {Ref: "incoming_lines", Moves: 1},
		}, uses)

		moved, err := repo.Merge(ctx, f.dup, f.keep)
		require.NoError(t, err)
		assert.ElementsMatch(t, uses, moved)

		_, err = repo.Get(ctx, f.dup)
		assert.ErrorIs(t, err, ledger.ErrAccountNotFound)
		var onKeep int64
		require.NoError(t, tx(ctx).Raw(`SELECT
			(SELECT count(*) FROM suppliers WHERE default_ledger_account_id = @k) +
			(SELECT count(*) FROM supplier_memories WHERE ledger_account_id = @k) +
			(SELECT count(*) FROM bank_rules WHERE ledger_account_id = @k) +
			(SELECT count(*) FROM moneybird_import_links WHERE target_id = CAST(@k AS text)) +
			(SELECT count(*) FROM incoming_document_lines WHERE ledger_account_id = @k)`, map[string]any{"k": f.keep}).Scan(&onKeep).Error)
		assert.EqualValues(t, 5, onKeep, "every setting now names the kept account")
		return nil
	}))
}

func TestLedgerRepo_BookedOrIssuedBlocksTheMerge(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()

	var f mergeFixture
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		f = seedMergeFixture(t, ctx, tid)
		var booked string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO incoming_documents (tenant_id, kind, status, document_date, currency) VALUES (?, 'receipt', 'booked', '2026-01-02', 'EUR') RETURNING id`,
			tid).Scan(&booked).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, quantity_milli, unit_price_minor, ledger_account_id) VALUES (?, ?, 0, 1000, 700, ?)`,
			tid, booked, f.dup).Error)

		uses, _, err := repo.ReferencesForMerge(ctx, f.dup, f.keep)
		require.NoError(t, err)
		assert.Contains(t, uses, ledger.MergeUse{Ref: "incoming_lines", Moves: 1, Blocks: 1}, "the draft moves, the booked one blocks")
		assert.ErrorIs(t, ledger.MergePlan{Uses: uses}.Check(), ledger.ErrMergeAccountUsed)

		return nil
	}))
	// Even past the check (a document booked meanwhile), the booked line
	// keeps the account and the delete refuses; nothing moved.
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		_, err := repo.Merge(ctx, f.dup, f.keep)
		return err
	})
	assert.ErrorIs(t, err, ledger.ErrMergeAccountUsed)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var other, keep, entryID string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position) VALUES (?, '4600', 'Travel', 'expenses', 2) RETURNING id`, tid).Scan(&keep).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position) VALUES (?, '4610', 'travel', 'expenses', 2) RETURNING id`, tid).Scan(&other).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO journal_entries (tenant_id, kind, entry_date) VALUES (?, 'manual', '2026-01-01') RETURNING id`, tid).Scan(&entryID).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, 100), (?, ?, 1, ?, -100)`,
			tid, entryID, other, tid, entryID, keep).Error)
		uses, _, err := repo.ReferencesForMerge(ctx, other, keep)
		require.NoError(t, err)
		assert.Equal(t, []ledger.MergeUse{{Ref: "journal_lines", Blocks: 1}}, uses)
		return nil
	}))
}

func TestLedgerRepo_MergeKeepsOneBankAccountPerLedgerAccount(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		add := func(code string) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position) VALUES (?, ?, 'Bank', 'liquid_assets', 1) RETURNING id`,
				tid, code).Scan(&id).Error)
			require.NoError(t, tx(ctx).Exec(`INSERT INTO financial_accounts (tenant_id, kind, name, currency, ledger_account_id) VALUES (?, 'bank', ?, 'EUR', ?)`,
				tid, "Account "+code, id).Error)
			return id
		}
		keep, dup := add("1100"), add("1110")
		uses, intoBank, err := repo.ReferencesForMerge(ctx, dup, keep)
		require.NoError(t, err)
		assert.True(t, intoBank)
		assert.ErrorIs(t, ledger.MergePlan{Uses: uses, IntoBankLinked: intoBank}.Check(), ledger.ErrMergeBothBankAccounts)
		_, err = repo.Merge(ctx, dup, keep)
		return err
	})
	assert.ErrorIs(t, err, ledger.ErrMergeBothBankAccounts)
}
