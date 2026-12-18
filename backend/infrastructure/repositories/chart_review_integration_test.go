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

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// reviewBooks is a shop with an issued invoice and a chart (held or not).
type reviewBooks struct {
	tid      string
	ctx      context.Context
	roles    map[ledger.Role]string
	invoice  string
	vatCode  string
	svc      *postingapp.Service
	journal  *repositories.JournalRepo
	ledger   *repositories.LedgerRepo
	setups   *repositories.LedgerSetupRepo
	index    *repositories.PostingRepo
	poster   *journalapp.Poster
	outbox   *eventrecordtest.Outbox
	db       *gorm.DB
}

func newReviewBooks(t *testing.T, held bool) *reviewBooks {
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	b := &reviewBooks{tid: tid, ctx: ctx, roles: map[ledger.Role]string{}, outbox: &eventrecordtest.Outbox{}, db: gdb,
		journal: repositories.NewJournalRepo(gdb), ledger: repositories.NewLedgerRepo(gdb), setups: repositories.NewLedgerSetupRepo(gdb),
		index: repositories.NewPostingRepo(gdb)}
	b.poster = journalapp.NewPoster(b.journal, b.ledger, repositories.NewPeriodsRepo(gdb), b.outbox)
	bank := repositories.NewBankingRepo(gdb)
	settings := repositories.NewTenantSettingsRepo(gdb)
	invRepo := repositories.NewInvoiceRepo(gdb)
	b.svc = postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: b.poster, Entries: b.journal, Index: b.index, Chart: b.ledger, Setups: b.setups, Settings: settings,
		Invoices: invRepo, Documents: repositories.NewIncomingDocumentRepo(gdb), Bank: bank, Matches: bank, Outbox: b.outbox,
	})
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		require.NoError(t, settings.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		plan = append(plan, ledger.Account{TenantID: tid, Code: "8100", Name: "Food sales", Type: ledger.Revenue})
		require.NoError(t, b.ledger.CreateAll(ctx, plan))
		for _, a := range plan {
			b.roles[a.Role] = a.ID
		}
		require.NoError(t, b.setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: time.Now().UTC(), Held: held}))

		var customerID string
		raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, 'Low', 'sales', 900) RETURNING id`, &b.vatCode, tid)
		raw(`INSERT INTO customers (tenant_id, email, first_name) VALUES (?, 'jan@example.com', 'Jan') RETURNING id`, &customerID, tid)
		inv := &invoices.Invoice{TenantID: tid, Status: invoices.Draft, Currency: "EUR", Language: "en", CustomerID: &customerID,
			BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}, PaymentTermDays: 14,
			Lines: []invoices.Line{{Description: "Carne Seca", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: &b.vatCode, VATRateBasisPoints: 900}}}
		require.NoError(t, invRepo.Create(ctx, inv))
		require.NoError(t, inv.Issue("2026-0001", day))
		require.NoError(t, invRepo.Update(ctx, inv))
		b.invoice = inv.ID
		return nil
	}))
	return b
}

func (b *reviewBooks) in(t *testing.T, fn func(ctx context.Context)) {
	t.Helper()
	require.NoError(t, tenant.WithTenant(b.ctx, b.db, func(ctx context.Context) error {
		fn(ctx)
		return nil
	}))
}

func (b *reviewBooks) saleEntries(t *testing.T) []journal.Entry {
	var out []journal.Entry
	b.in(t, func(ctx context.Context) {
		var err error
		out, _, err = b.journal.List(ctx, journal.Filter{SourceType: "sales_invoice", SourceID: b.invoice})
		require.NoError(t, err)
	})
	return out
}

func TestChartReview_Integration_heldChartPostsOnlyOnceStarted(t *testing.T) {
	t.Parallel()
	b := newReviewBooks(t, true)

	_, err := b.svc.SyncAll(b.ctx, false)
	require.NoError(t, err)
	assert.Empty(t, b.saleEntries(t), "held: nothing posted")
	b.in(t, func(ctx context.Context) {
		s, err := b.setups.Get(ctx)
		require.NoError(t, err)
		assert.True(t, s.Held)
		ids, err := b.index.Tenants(tenant.WithSuperAdmin(ctx))
		require.NoError(t, err)
		assert.NotContains(t, ids, b.tid, "the daily run skips a held chart")

		require.NoError(t, b.setups.Confirm(ctx, time.Now().UTC()))
		assert.ErrorIs(t, b.setups.Confirm(ctx, time.Now().UTC()), ledger.ErrChartConfirmed)
		s, err = b.setups.Get(ctx)
		require.NoError(t, err)
		assert.False(t, s.Held)
	})

	_, err = b.svc.SyncAll(b.ctx, true)
	require.NoError(t, err)
	got := b.saleEntries(t)
	require.Len(t, got, 1, "the catch-up after starting posts what waited")
}

// A use whose account only has posted entries moves; the next catch-up
// reverses those entries and posts them again on the new account. Once
// the account has an entry made by hand, the use stays.
func TestChartReview_Integration_movingAUseBooksItsDocumentsAgain(t *testing.T) {
	t.Parallel()
	b := newReviewBooks(t, false)
	_, err := b.svc.SyncAll(b.ctx, false)
	require.NoError(t, err)
	first := b.saleEntries(t)
	require.Len(t, first, 1)
	oldSales := b.roles[ledger.RoleSales]
	assert.Equal(t, oldSales, first[0].Lines[1].AccountID)

	var food string
	b.in(t, func(ctx context.Context) {
		require.NoError(t, tx(ctx).Raw(`SELECT id FROM ledger_accounts WHERE code = '8100'`).Scan(&food).Error)
		own, err := b.ledger.AccountsWithOwnLines(ctx, []string{oldSales})
		require.NoError(t, err)
		assert.False(t, own[oldSales], "only posted entries")
	})
	roles := appbookkeeping.NewLedgerRolesUseCase(b.db, b.ledger, b.outbox).WithRebooker(b.index)
	st, err := roles.Assign(b.ctx, ledger.RoleSales, food)
	require.NoError(t, err)
	assert.Equal(t, food, st.Account.ID)

	_, err = b.svc.SyncAll(b.ctx, true)
	require.NoError(t, err)
	all := b.saleEntries(t)
	require.Len(t, all, 3, "the first entry stays, is reversed, and the invoice posts again")
	var reversal, again, kept *journal.Entry
	for i := range all {
		switch {
		case all[i].Kind == journal.KindReversal:
			reversal = &all[i]
		case all[i].ID == first[0].ID:
			kept = &all[i]
		default:
			again = &all[i]
		}
	}
	require.NotNil(t, reversal)
	require.NotNil(t, again)
	require.NotNil(t, kept)
	assert.Equal(t, oldSales, kept.Lines[1].AccountID, "the posted entry is not edited")
	assert.Equal(t, food, again.Lines[1].AccountID, "booked on the account the use moved to")

	// An entry made by hand on the new account keeps the use there.
	b.in(t, func(ctx context.Context) {
		svc := journalapp.NewService(b.db, b.poster, b.journal, b.journal, repositories.NewPeriodsRepo(b.db))
		_, err := svc.CreateManual(ctx, time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), "", []journal.Line{
			{AccountID: b.roles[ledger.RoleBank], AmountMinor: 100}, {AccountID: food, AmountMinor: -100}})
		require.NoError(t, err)
	})
	_, err = roles.Assign(b.ctx, ledger.RoleSales, oldSales)
	assert.ErrorIs(t, err, ledger.ErrRoleInUse)
}

func TestChartReset_Integration_removesAChartOnlyPostingUsed(t *testing.T) {
	t.Parallel()
	b := newReviewBooks(t, false)
	_, err := b.svc.SyncAll(b.ctx, false)
	require.NoError(t, err)
	require.Len(t, b.saleEntries(t), 1)
	gdb := b.db
	resets := repositories.NewChartResetRepo(gdb)
	b.in(t, func(ctx context.Context) {
		require.NoError(t, tx(ctx).Exec(`UPDATE vat_codes SET revenue_account_id = ? WHERE id = ?`, b.roles[ledger.RoleSales], b.vatCode).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id) VALUES (?, 'Main', 'bank', 'EUR', ?)`,
			b.tid, b.roles[ledger.RoleBank]).Error)
		st, err := resets.ChartState(ctx)
		require.NoError(t, err)
		assert.Empty(t, st.Blockers(), "posted entries and the setup's own links do not block")
	})
	err = tenant.WithTenant(b.ctx, b.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`DELETE FROM journal_lines WHERE tenant_id = ?`, b.tid).Error
	})
	assert.ErrorContains(t, err, "JOURNAL_APPEND_ONLY", "outside a reset the journal stays append-only")
	err = tenant.WithTenant(b.ctx, b.db, func(ctx context.Context) error {
		if err := tx(ctx).Exec(`SELECT set_config('app.journal_reset', ?, true)`, "00000000-0000-0000-0000-000000000001").Error; err != nil {
			return err
		}
		return tx(ctx).Exec(`DELETE FROM journal_lines WHERE tenant_id = ?`, b.tid).Error
	})
	assert.ErrorContains(t, err, "JOURNAL_APPEND_ONLY", "a reset of another shop does not open this one's journal")

	out := &eventrecordtest.Outbox{}
	require.NoError(t, appbookkeeping.NewResetChartUseCase(gdb, b.setups, resets, out).Execute(b.ctx))
	ev, err := out.Only()
	require.NoError(t, err)
	assert.EqualValues(t, 1, ev.Payload["data"].(map[string]any)["entries"])

	b.in(t, func(ctx context.Context) {
		count := func(q string) (n int64) {
			require.NoError(t, tx(ctx).Raw(q).Scan(&n).Error, q)
			return n
		}
		for _, q := range []string{
			`SELECT COUNT(*) FROM ledger_accounts`, `SELECT COUNT(*) FROM chart_setups`, `SELECT COUNT(*) FROM journal_entries`,
			`SELECT COUNT(*) FROM journal_lines`, `SELECT COUNT(*) FROM posting_checks`,
			`SELECT COUNT(*) FROM vat_codes WHERE revenue_account_id IS NOT NULL`,
			`SELECT COUNT(*) FROM financial_accounts WHERE ledger_account_id IS NOT NULL`,
		} {
			assert.Zero(t, count(q), q)
		}
		assert.Equal(t, int64(1), count(`SELECT COUNT(*) FROM invoices`), "documents stay")
		assert.Equal(t, int64(1), count(`SELECT COUNT(*) FROM financial_accounts`))
	})
}

func TestChartReset_Integration_refusedWhenTheShopUsedTheChart(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		set  func(t *testing.T, ctx context.Context, b *reviewBooks)
		want ledger.ResetBlocker
	}{
		"entry by hand": {func(t *testing.T, ctx context.Context, b *reviewBooks) {
			svc := journalapp.NewService(b.db, b.poster, b.journal, b.journal, repositories.NewPeriodsRepo(b.db))
			_, err := svc.CreateManual(ctx, time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), "", []journal.Line{
				{AccountID: b.roles[ledger.RoleBank], AmountMinor: 100}, {AccountID: b.roles[ledger.RoleSales], AmountMinor: -100}})
			require.NoError(t, err)
		}, ledger.BlockOwnEntries},
		"filed VAT": {func(t *testing.T, ctx context.Context, b *reviewBooks) {
			require.NoError(t, tx(ctx).Exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes)
				VALUES (?, '2026-07-01', '2026-09-30', 'quarter', NOW(), '{}')`, b.tid).Error)
		}, ledger.BlockVATFiled},
		"closed year": {func(t *testing.T, ctx context.Context, b *reviewBooks) {
			require.NoError(t, tx(ctx).Exec(`INSERT INTO financial_years (tenant_id, start_date, end_date, closed_at)
				VALUES (?, '2025-01-01', '2025-12-31', NOW())`, b.tid).Error)
		}, ledger.BlockYearClosed},
		"category on a line": {func(t *testing.T, ctx context.Context, b *reviewBooks) {
			require.NoError(t, tx(ctx).Exec(`UPDATE invoice_lines SET ledger_account_id = ? WHERE invoice_id = ?`, b.roles[ledger.RoleSales], b.invoice).Error)
		}, ledger.BlockAccountsInUse},
		"imported": {func(t *testing.T, ctx context.Context, b *reviewBooks) {
			require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id)
				VALUES (?, '1', 'ledger_account', '1', ?)`, b.tid, b.roles[ledger.RoleSales]).Error)
		}, ledger.BlockImported},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			b := newReviewBooks(t, false)
			gdb := b.db
			resets := repositories.NewChartResetRepo(gdb)
			b.in(t, func(ctx context.Context) { c.set(t, ctx, b) })
			b.in(t, func(ctx context.Context) {
				st, err := resets.ChartState(ctx)
				require.NoError(t, err)
				assert.Equal(t, []ledger.ResetBlocker{c.want}, st.Blockers())
			})
			err := appbookkeeping.NewResetChartUseCase(gdb, b.setups, resets, &eventrecordtest.Outbox{}).Execute(b.ctx)
			assert.ErrorIs(t, err, ledger.ErrResetBlocked)
			b.in(t, func(ctx context.Context) {
				var n int64
				require.NoError(t, tx(ctx).Raw(`SELECT COUNT(*) FROM ledger_accounts`).Scan(&n).Error)
				assert.NotZero(t, n, "nothing removed")
			})
		})
	}
}

// At volume (many posted entries on one account) the checks a use move
// and a reset make stay fast and go through their indexes.
func TestChartReview_Integration_checksAtVolume(t *testing.T) {
	t.Parallel()
	b := newReviewBooks(t, false)
	gdb := b.db
	sales, debtors := b.roles[ledger.RoleSales], b.roles[ledger.RoleDebtors]
	b.in(t, func(ctx context.Context) {
		require.NoError(t, tx(ctx).Exec(`WITH e AS (
				INSERT INTO journal_entries (tenant_id, kind, entry_date, source_type, source_id, source_version)
				SELECT ?, 'auto', DATE '2026-01-01' + (g % 300), 'sales_invoice', gen_random_uuid(), 1 FROM generate_series(1, ?) g
				RETURNING id)
			INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor)
			SELECT ?, e.id, p.pos, CASE p.pos WHEN 0 THEN ?::uuid ELSE ?::uuid END, CASE p.pos WHEN 0 THEN 100 ELSE -100 END
			FROM e CROSS JOIN (VALUES (0), (1)) AS p(pos)`, b.tid, volume(20000, 400), b.tid, debtors, sales).Error)
		require.NoError(t, tx(ctx).Exec(`ANALYZE journal_entries`).Error)
		require.NoError(t, tx(ctx).Exec(`ANALYZE journal_lines`).Error)

		start := time.Now()
		own, err := b.ledger.AccountsWithOwnLines(ctx, []string{sales, debtors})
		require.NoError(t, err)
		assert.Empty(t, own)
		assertNotSlow(t, time.Since(start), time.Second)
		t.Logf("own lines on 2 accounts over %d posted lines: %v", 2*volume(20000, 400), time.Since(start))

		start = time.Now()
		st, err := repositories.NewChartResetRepo(gdb).ChartState(ctx)
		require.NoError(t, err)
		assert.Empty(t, st.Blockers())
		assertNotSlow(t, time.Since(start), time.Second)
		t.Logf("reset state: %v", time.Since(start))
		// Planned as at volume: through an index wherever one serves.
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		var ownPlan []string
		require.NoError(t, tx(ctx).Raw(`EXPLAIN ANALYZE SELECT a.id::text FROM ledger_accounts a WHERE a.id IN @ids AND (
	EXISTS (SELECT 1 FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
		WHERE e.tenant_id = a.tenant_id AND e.kind NOT IN ('auto', 'reversal') AND l.ledger_account_id = a.id)
	OR EXISTS (SELECT 1 FROM journal_entries e JOIN journal_entries o ON o.id = e.reverses_entry_id
		JOIN journal_lines l ON l.entry_id = e.id
		WHERE e.tenant_id = a.tenant_id AND e.reverses_entry_id IS NOT NULL AND o.kind <> 'auto' AND l.ledger_account_id = a.id))`,
			map[string]any{"ids": []string{sales, debtors}}).Scan(&ownPlan).Error)
		assert.NotContains(t, strings.Join(ownPlan, "\n"), "Seq Scan on journal_entries", "read through the own-entries index")
		t.Logf("own lines plan:\n%s", strings.Join(ownPlan, "\n"))

		var plan []string
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT 1 FROM journal_entries e WHERE e.kind NOT IN ('auto', 'reversal') LIMIT 1`).Scan(&plan).Error)
		assert.Contains(t, strings.Join(plan, "\n"), "journal_entries_own_idx")
	})
}
