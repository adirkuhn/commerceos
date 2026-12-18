//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	vatapp "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// seedVATLedger books, straight into the tables, a shop's ledger of n
// home sales spread over 2022-10-01 to 2026-09-30 (three lines each, a
// sales_invoice document per entry) and its quarterly VAT periods from Q4
// 2022 to Q4 2026; with filed, all but the last are filed. Returns the 21%
// code.
func seedVATLedger(t *testing.T, db *gorm.DB, tid string, n int, filed bool) string {
	t.Helper()
	var code string
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		// Triggers off: the per-row balance and lock checks would only
		// slow the seed; every entry below is balanced and dated open.
		require.NoError(t, tx.Exec(`SET LOCAL session_replication_role = replica`).Error)
		require.NoError(t, tx.Exec(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role) VALUES
			(?, '1300', 'Debtors', 'current_assets', 1, 'debtors'),
			(?, '8000', 'Sales', 'revenue', 2, ''),
			(?, '1610', 'VAT owed', 'current_liabilities', 3, 'vat_payable')`, tid, tid, tid).Error)
		require.NoError(t, tx.Raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
			VALUES (?, 'sales_high', '21%', 'sales', 2100, '["1a"]'::jsonb, TRUE, 0) RETURNING id`, tid).Scan(&code).Error)
		require.NoError(t, tx.Exec(`INSERT INTO journal_entries (tenant_id, kind, entry_date, source_type, source_id, source_version, created_at)
			SELECT ?, 'auto', DATE '2022-10-01' + (g % 1461), 'sales_invoice', gen_random_uuid(), 1, now()
			FROM generate_series(1, ?) g`, tid, n).Error)
		require.NoError(t, tx.Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor, vat_code_id)
			SELECT e.tenant_id, e.id, v.pos, a.id, v.amount, CASE WHEN v.pos > 0 THEN ?::uuid END
			FROM journal_entries e
			CROSS JOIN (VALUES (0, '1300', 12100), (1, '8000', -10000), (2, '1610', -2100)) v (pos, code, amount)
			JOIN ledger_accounts a ON a.tenant_id = e.tenant_id AND a.code = v.code
			WHERE e.tenant_id = ?`, code, tid).Error)
		return tx.Exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes, filed_elsewhere)
			SELECT ?, s::date, (s + interval '3 months' - interval '1 day')::date, 'quarter',
				CASE WHEN f THEN TIMESTAMPTZ '2026-12-01' END, CASE WHEN f THEN '{}'::jsonb END, f
			FROM generate_series(DATE '2022-10-01', DATE '2026-10-01', interval '3 months') s
			CROSS JOIN LATERAL (SELECT ?::boolean AND s < DATE '2026-10-01' AS f) filed`, tid, filed).Error
	}))
	return code
}

// bookOpenChanges books, in the open Q4 2026, what changes filed periods:
// reversals of k sales dated in Q1 2023 and their documents posted again
// (version 2), k late sales dated in Q2 2025, and m plain Q4 sales.
func bookOpenChanges(t *testing.T, db *gorm.DB, tid, code string, k, m int) {
	t.Helper()
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec(`SET LOCAL session_replication_role = replica`).Error)
		require.NoError(t, tx.Exec(`CREATE TEMP TABLE reversed ON COMMIT DROP AS
			SELECT id, source_id FROM journal_entries
			WHERE tenant_id = ? AND entry_date BETWEEN DATE '2023-01-01' AND DATE '2023-03-31' ORDER BY id LIMIT ?`, tid, k).Error)
		require.NoError(t, tx.Exec(`INSERT INTO journal_entries (tenant_id, kind, entry_date, reverses_entry_id)
			SELECT ?, 'reversal', DATE '2026-10-15', id FROM reversed`, tid).Error)
		require.NoError(t, tx.Exec(`INSERT INTO journal_entries (tenant_id, kind, entry_date, source_type, source_id, source_version)
			SELECT ?, 'auto', DATE '2026-10-15', 'sales_invoice', source_id, 2 FROM reversed`, tid).Error)
		require.NoError(t, tx.Exec(`INSERT INTO journal_entries (tenant_id, kind, entry_date, document_date, source_type, source_id, source_version)
			SELECT ?, 'auto', DATE '2026-10-20', DATE '2025-05-10', 'sales_invoice', gen_random_uuid(), 1 FROM generate_series(1, ?)`, tid, k).Error)
		require.NoError(t, tx.Exec(`INSERT INTO journal_entries (tenant_id, kind, entry_date, source_type, source_id, source_version)
			SELECT ?, 'auto', DATE '2026-10-01' + (g % 70), 'sales_invoice', gen_random_uuid(), 1 FROM generate_series(1, ?) g`, tid, m).Error)
		// Lines for the new entries: a reversal negates its entry's lines.
		return tx.Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor, vat_code_id)
			SELECT e.tenant_id, e.id, v.pos, a.id, CASE WHEN e.kind = 'reversal' THEN -v.amount ELSE v.amount END,
				CASE WHEN v.pos > 0 THEN ?::uuid END
			FROM journal_entries e
			CROSS JOIN (VALUES (0, '1300', 12100), (1, '8000', -10000), (2, '1610', -2100)) v (pos, code, amount)
			JOIN ledger_accounts a ON a.tenant_id = e.tenant_id AND a.code = v.code
			WHERE e.tenant_id = ? AND e.entry_date >= DATE '2026-10-01'`, code, tid).Error
	}))
}

// The VAT returns list of a shop with years of imported books and every
// past period filed stays fast: it reads the filed boxes and asks in one
// query which filed periods changed since, and the period page works out
// the correction of that one period by index. Run as the app role, so
// RLS scopes the reads as in production, among another shop's books.
func TestVATReturn_Integration_listFastWithManyFiledPeriods(t *testing.T) {
	t.Parallel()
	super, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	const changes = 30
	sales, open := volume(22000, 1000), volume(2000, 100)
	code := seedVATLedger(t, super, tid, sales, true)
	other, _ := newTestTenant()
	seedVATLedger(t, super, other, sales, true)
	bookOpenChanges(t, super, tid, code, changes, open)
	require.NoError(t, super.Exec(`ANALYZE journal_entries; ANALYZE journal_lines; ANALYZE vat_periods; ANALYZE vat_codes; ANALYZE ledger_accounts`).Error)

	store := repositories.NewVATReturnRepo(db)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	svc := vatapp.NewService(vatapp.Deps{DB: db, Store: store, OSS: store, Outbox: &eventrecordtest.Outbox{}, Now: func() time.Time { return now }})

	start := time.Now()
	list, err := svc.Returns(ctx)
	took := time.Since(start)
	require.NoError(t, err)
	t.Logf("list of %d returns: %s", len(list), took)
	assertNotSlow(t, took, 500*time.Millisecond, "the list of 16 filed periods among %d entries", 2*sales)
	require.Len(t, list, 17, "Q4 2022 to Q4 2026")
	assert.Equal(t, vatapp.Open, list[0].Status)
	changed := map[string]bool{}
	for _, s := range list[1:] {
		assert.Equal(t, vatapp.Filed, s.Status)
		assert.Nil(t, s.Correction, "the list leaves the correction to the period's page")
		if s.Changed {
			changed[s.Period.Start.Format(time.DateOnly)] = true
		}
	}
	assert.Equal(t, map[string]bool{"2023-01-01": true, "2025-04-01": true}, changed, "reversed and posted again; booked late")
	assert.Equal(t, vatreturn.Amounts{Turnover: int64(open+changes) * 100, VAT: int64(open+changes) * 21}, list[0].Boxes[vatreturn.Box1a],
		"Q4's boxes count its changes of filed periods until they are filed as corrections")

	byStart := map[string]vatreturn.Period{}
	for _, s := range list {
		byStart[s.Period.Start.Format(time.DateOnly)] = s.Period
	}
	start = time.Now()
	q1, err := svc.Return(ctx, byStart["2023-01-01"].ID)
	t.Logf("one period's page: %s", time.Since(start))
	require.NoError(t, err)
	assertNotSlow(t, time.Since(start), 500*time.Millisecond)
	require.NotNil(t, q1.Correction)
	assert.True(t, q1.Changed)
	assert.Equal(t, 2*changes, q1.Correction.Entries, "each reversal and its document's next version")
	assert.Equal(t, vatreturn.Amounts{}, q1.Correction.Boxes[vatreturn.Box1a], "posted again unchanged: nets to nothing")
	q2, err := svc.Return(ctx, byStart["2025-04-01"].ID)
	require.NoError(t, err)
	require.NotNil(t, q2.Correction)
	assert.Equal(t, changes, q2.Correction.Entries)
	assert.Equal(t, vatreturn.Amounts{Turnover: changes * 100, VAT: changes * 21}, q2.Correction.Boxes[vatreturn.Box1a])
	q3, err := svc.Return(ctx, byStart["2024-01-01"].ID)
	require.NoError(t, err)
	assert.Nil(t, q3.Correction)
	assert.False(t, q3.Changed)

	// The plans start from the open entries (by date) and look up each
	// one's reversed entry, earlier versions and lines by index: no step
	// reads the shop's whole ledger, let alone other shops'.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		// Planned as at volume: through an index wherever one serves.
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		correction, args := store.CorrectionRowsQuery(ctx, byStart["2023-01-01"])
		changedQ, changedArgs := store.ChangedSinceFiledQuery(ctx, filedOf(list))
		for name, plan := range map[string]string{
			"correction": explain(t, ctx, correction, args),
			"changed":    explain(t, ctx, changedQ, changedArgs),
		} {
			t.Logf("%s plan:\n%s", name, plan)
			assert.NotContains(t, plan, "Seq Scan on journal_entries", name)
			assert.NotContains(t, plan, "Seq Scan on journal_lines", name)
			assert.NotContains(t, plan, "journal_lines_vat_code_idx", name+": not every VAT line of the shop")
			assert.Contains(t, plan, "Index Cond: ((tenant_id = '"+tid+"'::uuid) AND (entry_date > '2026-09-30'::date))", name+": the open entries by date")
			assert.Contains(t, plan, "Index Scan using journal_entries_source_lookup_idx on journal_entries o", name+": the later-version lookup by index")
			assert.Contains(t, plan, "Index Scan using journal_entries_pkey on journal_entries rv", name+": the reversed entry by id")
		}
		return nil
	}))
}

// A shop that moved here with four years of books marks every past return
// filed elsewhere in one go: one read of the boxes, one write, and the
// list after it, all well within a request.
func TestVATReturn_Integration_fileElsewhereFourYearsAtOnce(t *testing.T) {
	t.Parallel()
	super, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	code := seedVATLedger(t, super, tid, volume(22000, 1000), false)
	bookOpenChanges(t, super, tid, code, 30, volume(2000, 100))
	require.NoError(t, super.Exec(`ANALYZE journal_entries; ANALYZE journal_lines; ANALYZE vat_periods`).Error)

	store := repositories.NewVATReturnRepo(db)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	out := &eventrecordtest.Outbox{}
	svc := vatapp.NewService(vatapp.Deps{DB: db, Store: store, OSS: store, Outbox: out, Now: func() time.Time { return now }})
	list, err := svc.Returns(ctx)
	require.NoError(t, err)
	require.Len(t, list, 17)
	q3, q4of2022 := list[1].Period, list[16].Boxes
	require.Equal(t, "2026-07-01", q3.Start.Format(time.DateOnly))
	require.NotEmpty(t, q4of2022[vatreturn.Box1a].VAT)

	start := time.Now()
	list, err = svc.FileElsewhere(ctx, q3.ID)
	took := time.Since(start)
	require.NoError(t, err)
	t.Logf("16 periods marked filed elsewhere: %s", took)
	assertNotSlow(t, took, time.Second)
	assert.Len(t, out.Events, 16)
	require.Len(t, list, 17)
	changed := 0
	for _, s := range list[1:] {
		require.Equal(t, vatapp.Filed, s.Status)
		assert.True(t, s.Period.Filed.Elsewhere)
		if s.Changed {
			changed++
		}
	}
	assert.Equal(t, 2, changed, "the reversed sales' quarter and the late sales' one")
	assert.Equal(t, q4of2022, list[16].Boxes, "Q4 2022 keeps the journal's boxes")
}

func filedOf(list []vatapp.Summary) []vatreturn.Period {
	var out []vatreturn.Period
	for _, s := range list {
		if s.Period.Filed != nil {
			out = append(out, s.Period)
		}
	}
	return out
}

func explain(t *testing.T, ctx context.Context, q string, args []any) string {
	t.Helper()
	var plan []string
	require.NoError(t, tx(ctx).Raw(`EXPLAIN ANALYZE `+q, args...).Scan(&plan).Error)
	return strings.Join(plan, "\n")
}
