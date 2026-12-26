//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// saleInvoice stores an invoice of one 10.00 line at 21% (12.10): issued
// in the shop's series with number, or recorded from elsewhere (external)
// with it; a draft when number is "". paid are its payments.
func saleInvoice(t *testing.T, ctx context.Context, repo *repositories.InvoiceRepo, vatID, number string, external bool, day time.Time, paid ...int64) *invoices.Invoice {
	t.Helper()
	inv := &invoices.Invoice{TenantID: tenant.IDFromContext(ctx), Status: invoices.Draft, Currency: "EUR", Language: "en", PaymentTermDays: 14,
		BillTo:    invoices.BillTo{Name: "Example Shop B.V."},
		Lines:     []invoices.Line{{Description: "Coffee beans", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &vatID, VATRateBasisPoints: 2100}},
		CreatedAt: day, UpdatedAt: day}
	if number != "" {
		inv.IssueDate = &day
		if external {
			require.NoError(t, inv.RecordExternal(number, day, nil))
		} else {
			require.NoError(t, inv.Issue(number, day))
		}
	}
	require.NoError(t, repo.Create(ctx, inv))
	for _, p := range paid {
		pay := invoices.Payment{InvoiceID: inv.ID, PaidOn: day, AmountMinor: p, CreatedAt: day}
		require.NoError(t, repo.AddPayment(ctx, &pay))
	}
	got, err := repo.Get(ctx, inv.ID)
	require.NoError(t, err)
	return got
}

func TestInvoiceDedupe_CandidatesAndSources(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(db), tid)
		own := saleInvoice(t, ctx, repo, vatID, "2026-0001", false, day)
		ext := saleInvoice(t, ctx, repo, vatID, "2026 0001", true, day, 1210)
		saleInvoice(t, ctx, repo, vatID, "2026-0002", false, day)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO `+repositories.ImportLinksTable+` (tenant_id, administration_id, kind, source_id, target_id)
			VALUES (?, 'adm', 'sales_invoice', '77', ?)`, tid, ext.ID).Error)
		require.NoError(t, repositories.NewPartyRepo(db).Add(ctx, []dedupe.Ref{{Entity: invoices.RefEntity, EntityID: own.ID,
			Source: "webshop", ConnectionID: "c1", ExternalID: "991"}}))

		got, err := repo.DedupeCandidates(ctx, []string{invoices.NumberKey("2026/0001")})
		require.NoError(t, err)
		require.Len(t, got, 2, "both numbers compare the same")
		byID := map[string]invoices.Stored{got[0].ID: got[0], got[1].ID: got[1]}
		assert.Equal(t, []invoices.SourceRef{{Source: "webshop", ConnectionID: "c1", ExternalID: "991"}}, byID[own.ID].Sources)
		assert.Equal(t, []invoices.SourceRef{{Source: invoices.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "77"}}, byID[ext.ID].Sources)
		assert.Equal(t, int64(1210), byID[ext.ID].Gross())
		assert.Equal(t, 1, byID[ext.ID].Payments)
		assert.Equal(t, int64(1210), byID[ext.ID].PaidMinor)

		all, err := repo.AllStored(ctx)
		require.NoError(t, err)
		assert.Len(t, all, 3)
		pairs := invoices.Suspected(all)
		require.Len(t, pairs, 1)
		assert.Equal(t, own.ID, pairs[0].Keep.ID, "the one issued here is kept")
		assert.True(t, pairs[0].Strong)
		return nil
	}))
}

func TestInvoiceDedupe_MergeMovesEverything(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error, q) }
		count := func(q string, args ...any) int64 {
			var n int64
			require.NoError(t, tx(ctx).Raw(q, args...).Scan(&n).Error, q)
			return n
		}
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(db), tid)
		_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
		keep := saleInvoice(t, ctx, repo, vatID, "2026-0001", false, day)
		drop := saleInvoice(t, ctx, repo, vatID, "2026-0001", true, day, 1210)
		var orderID, account, txID string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code,
			occurred_at, created_at, updated_at) VALUES (?, 'pos', 'POS-1', 'POS-1', ?, 'EUR', now(), now(), now()) RETURNING id`, tid, warehouseID).Scan(&orderID).Error)
		exec(`UPDATE invoices SET sales_order_id = ?, file_url = 'mem://orig', file_name = 'orig.pdf' WHERE id = ?`, orderID, drop.ID)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency) VALUES (?, 'Bank', 'bank', 'EUR') RETURNING id`, tid).Scan(&account).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO bank_transactions (tenant_id, account_id, booking_date, amount_minor, source) VALUES (?, ?, ?, 1210, 'manual') RETURNING id`,
			tid, account, day).Scan(&txID).Error)
		exec(`INSERT INTO bank_match_proposals (tenant_id, transaction_id, invoice_id, reasons) VALUES (?, ?, ?, '{amount}')`, tid, txID, drop.ID)
		exec(`INSERT INTO `+repositories.ImportLinksTable+` (tenant_id, administration_id, kind, source_id, target_id) VALUES (?, 'adm', 'external_sales_invoice', '5', ?),
			(?, 'adm', 'original', '5', ?)`, tid, drop.ID, tid, drop.ID)
		require.NoError(t, repositories.NewPartyRepo(db).Add(ctx, []dedupe.Ref{{Entity: invoices.RefEntity, EntityID: drop.ID, Source: "till", ExternalID: "r-9"}}))

		merged, err := repo.Merge(ctx, keep.ID, drop.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, merged.Payments)
		require.NotNil(t, merged.RemovedFile, "one issued here keeps no original: the file is the caller's to delete")
		assert.Equal(t, "mem://orig", merged.RemovedFile.URL)

		got, err := repo.Get(ctx, keep.ID)
		require.NoError(t, err)
		assert.Equal(t, "2026-0001", got.Number)
		require.Len(t, got.Payments, 1)
		require.NotNil(t, got.SalesOrderID)
		assert.Equal(t, orderID, *got.SalesOrderID, "the order moved")
		_, err = repo.Get(ctx, drop.ID)
		assert.ErrorIs(t, err, invoices.ErrNotFound)
		assert.EqualValues(t, 1, count(`SELECT count(*) FROM bank_match_proposals WHERE invoice_id = ?`, keep.ID))
		assert.EqualValues(t, 2, count(`SELECT count(*) FROM `+repositories.ImportLinksTable+` WHERE target_id = ?`, keep.ID))
		assert.EqualValues(t, 1, count(`SELECT count(*) FROM external_refs WHERE entity = 'invoice' AND entity_id = ?`, keep.ID))
		return nil
	}))
}

func TestInvoiceDedupe_MergeKeepsTheBooksBalanced(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	journalRepo, ledgerRepo, setups := repositories.NewJournalRepo(gdb), repositories.NewLedgerRepo(gdb), repositories.NewLedgerSetupRepo(gdb)
	settingsRepo, invRepo, bankRepo := repositories.NewTenantSettingsRepo(gdb), repositories.NewInvoiceRepo(gdb), repositories.NewBankingRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	poster := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: invRepo,
		Documents: repositories.NewIncomingDocumentRepo(gdb), Bank: bankRepo, Matches: bankRepo, Outbox: outbox,
	})
	vatRepo := repositories.NewVATCodeRepo(gdb)
	svc := appinvoices.NewService(gdb, invRepo, repositories.NewCustomerRepo(gdb), nil, vatRepo, settingsRepo, outbox).
		WithClock(func() time.Time { return day.AddDate(0, 0, 5) }).
		WithDedupe(appinvoices.Dedupe{Store: invRepo, Merger: invRepo, Bookings: invRepo, Locks: repositories.NewPeriodsRepo(gdb)})

	roles := map[ledger.Role]string{}
	var keep, drop *invoices.Invoice
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		for _, a := range plan {
			roles[a.Role] = a.ID
		}
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: day.AddDate(0, -1, 0)}))
		vatID := seedVATCode(t, ctx, *vatRepo, tid)
		// An order rule's invoice, and the same sale imported from the
		// bookkeeping app before, paid there.
		keep = saleInvoice(t, ctx, invRepo, vatID, "2026-0001", false, day)
		drop = saleInvoice(t, ctx, invRepo, vatID, "2026-0001", true, day, 1210)
		return nil
	}))
	n, err := poster.SyncAll(ctx, false)
	require.NoError(t, err)
	require.Zero(t, n)

	balances := func() (map[string]int64, int) {
		out := map[string]int64{}
		var entries int
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var rows []struct {
				AccountID string
				Sum       int64
			}
			require.NoError(t, tx(ctx).Raw(`SELECT ledger_account_id AS account_id, sum(amount_minor) AS sum FROM journal_lines GROUP BY ledger_account_id`).Scan(&rows).Error)
			for _, r := range rows {
				out[r.AccountID] = r.Sum
			}
			return tx(ctx).Raw(`SELECT count(*) FROM journal_entries`).Scan(&entries).Error
		}))
		return out, entries
	}
	before, entriesBefore := balances()
	assert.Equal(t, int64(-420), before[roles[ledger.RoleVATPayable]], "both booked: the VAT counted twice")
	assert.Equal(t, int64(1210), before[roles[ledger.RoleDebtors]], "both booked, one paid")

	got, err := svc.Merge(ctx, keep.ID, drop.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.StatePaid, got.Settlement(day).State)
	assert.Equal(t, "2026-0001", got.Number)

	var repost []any
	for _, e := range outbox.Events {
		if e.Subject == "invoices.invoice.merged" {
			repost, _ = e.Payload["data"].(map[string]any)["repost"].([]any)
		}
	}
	require.Len(t, repost, 3)
	for _, r := range repost {
		typ, id, _ := strings.Cut(r.(string), ":")
		require.NoError(t, poster.Sync(ctx, posting.SourceType(typ), id))
	}

	after, entriesAfter := balances()
	var total int64
	for _, v := range after {
		total += v
	}
	assert.Zero(t, total, "the journal balances")
	assert.Zero(t, after[roles[ledger.RoleDebtors]], "the kept invoice is paid: nothing owed")
	assert.Equal(t, int64(-210), after[roles[ledger.RoleVATPayable]], "the VAT counted once")
	assert.Equal(t, int64(-1000), after[roles[ledger.RoleSales]], "the revenue counted once")
	assert.Greater(t, entriesAfter, entriesBefore, "entries are added, never edited or deleted")
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var reversed int
		require.NoError(t, tx(ctx).Raw(`SELECT count(*) FROM journal_entries e JOIN journal_entries r ON r.reverses_entry_id = e.id
			WHERE e.source_type = 'sales_invoice' AND e.source_id = ?`, drop.ID).Scan(&reversed).Error)
		assert.Equal(t, 1, reversed, "the removed invoice's entry is reversed")
		return nil
	}))
}

func TestInvoiceDedupe_AllStoredIsQuickOnManyInvoices(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	n := volume(20000, 1000)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error, q) }
		// n issued invoices, every hundredth also recorded from
		// elsewhere with the same number.
		exec(`INSERT INTO invoices (tenant_id, number, status, currency, issue_date, due_date, external, bill_to_name)
			SELECT ?, '2026-' || lpad(g::text, 5, '0'), 'issued', 'EUR', DATE '2026-01-01' + (g % 300), DATE '2026-02-01' + (g % 300), FALSE, 'Example'
			FROM generate_series(1, ?) g`, tid, n)
		exec(`INSERT INTO invoices (tenant_id, number, status, currency, issue_date, due_date, external, bill_to_name)
			SELECT ?, '2026 ' || lpad(g::text, 5, '0'), 'issued', 'EUR', DATE '2026-01-01' + (g % 300), DATE '2026-02-01' + (g % 300), TRUE, 'Example'
			FROM generate_series(100, ?, 100) g`, tid, n)
		exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			SELECT tenant_id, id, 0, 'Coffee', 1000, 1000 + right(number, 5)::int, 2100 FROM invoices`)
		return nil
	}))
	repo := repositories.NewInvoiceRepo(db)
	// All of them is a few queries, whatever the number of invoices: never
	// one per invoice.
	reads := queryPlans(t, ctx, db, func(ctx context.Context) error {
		_, err := repo.AllStored(ctx)
		return err
	})
	assert.LessOrEqual(t, len(reads), 6, "queries for %d invoices", n+n/100)

	start := time.Now()
	var all []invoices.Stored
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) (err error) {
		all, err = repo.AllStored(ctx)
		return err
	}))
	pairs := invoices.Suspected(all)
	elapsed := time.Since(start)
	assert.Len(t, all, n+n/100)
	assert.Len(t, pairs, n/100, "each hundredth with its copy")
	for _, p := range pairs {
		assert.True(t, p.Strong)
		assert.False(t, p.Keep.External)
	}
	assertNotSlow(t, elapsed, 3*time.Second)

	// An import's lookup of a batch's numbers is an index scan.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Exec(`ANALYZE invoices`).Error)
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		var plan []string
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT id FROM invoices WHERE tenant_id = ? AND number <> '' AND party_key(number) IN ('202600100', '202600200')`,
			tid).Scan(&plan).Error)
		assert.Contains(t, strings.Join(plan, "\n"), "invoices_number_key_idx")
		got, err := repo.DedupeCandidates(ctx, []string{"202600100"})
		require.NoError(t, err)
		assert.Len(t, got, 2)
		return nil
	}))
}
