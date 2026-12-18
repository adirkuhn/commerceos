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
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	apppaydedupe "github.com/adirkuhn/commerceos/application/paydedupe"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An invoice of 12.10 paid twice: once by an order rule (booked on the
// payment provider's account), once by the bookkeeping import a day
// later (waiting for its bank transaction). Listing finds the pair;
// merging removes the import's, moves its source id onto the rule's, and
// the posting of the event reverses the removed one's entry: the journal
// balances and nothing is owed or overpaid.
func TestPaymentDedupe_ListMergeAndTheBooks(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	journalRepo, ledgerRepo, setups := repositories.NewJournalRepo(gdb), repositories.NewLedgerRepo(gdb), repositories.NewLedgerSetupRepo(gdb)
	settingsRepo, invRepo, bankRepo := repositories.NewTenantSettingsRepo(gdb), repositories.NewInvoiceRepo(gdb), repositories.NewBankingRepo(gdb)
	store := repositories.NewPaymentDedupeRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	poster := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: invRepo,
		Documents: repositories.NewIncomingDocumentRepo(gdb), Bank: bankRepo, Matches: bankRepo, Outbox: outbox,
	})
	svc := apppaydedupe.NewService(apppaydedupe.Deps{DB: gdb, Store: store, Invoices: invRepo, Incoming: repositories.NewIncomingDocumentRepo(gdb),
		Locks: repositories.NewPeriodsRepo(gdb), Outbox: outbox, Now: func() time.Time { return day.AddDate(0, 0, 5) }})

	roles := map[ledger.Role]string{}
	var inv *invoices.Invoice
	var ruleID, importID string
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
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tid)
		inv = saleInvoice(t, ctx, invRepo, vatID, "2026-0001", false, day)
		bank := roles[ledger.RoleBank]
		rule := invoices.Payment{InvoiceID: inv.ID, PaidOn: day, AmountMinor: 1210, LedgerAccountID: &bank, CreatedAt: day}
		require.NoError(t, invRepo.AddPayment(ctx, &rule))
		imported := invoices.Payment{InvoiceID: inv.ID, PaidOn: day.AddDate(0, 0, 1), AmountMinor: 1210, CreatedAt: day}
		require.NoError(t, invRepo.AddPayment(ctx, &imported))
		ruleID, importID = rule.ID, imported.ID
		return store.Add(ctx, []dedupe.Ref{
			{Entity: paydedupe.InvoiceEntity, EntityID: rule.ID, Source: paydedupe.SourceOrder, ExternalID: "order-1"},
			{Entity: paydedupe.InvoiceEntity, EntityID: imported.ID, Source: paydedupe.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "p-9"},
		})
	}))
	_, err := poster.SyncAll(ctx, false)
	require.NoError(t, err)

	pairs, err := svc.Suspected(ctx)
	require.NoError(t, err)
	require.Len(t, pairs, 1)
	assert.Equal(t, ruleID, pairs[0].Keep.ID, "the one booked on an account stays")
	assert.Equal(t, importID, pairs[0].Drop.ID)
	assert.Equal(t, paydedupe.ReasonTwoSources, pairs[0].Reason)
	assert.Equal(t, inv.ID, pairs[0].Document.ID)

	balances := func() map[string]int64 {
		out := map[string]int64{}
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var rows []struct {
				AccountID string
				Sum       int64
			}
			require.NoError(t, tx(ctx).Raw(`SELECT ledger_account_id AS account_id, sum(amount_minor) AS sum FROM journal_lines GROUP BY ledger_account_id`).Scan(&rows).Error)
			for _, r := range rows {
				out[r.AccountID] = r.Sum
			}
			return nil
		}))
		return out
	}
	assert.Equal(t, int64(-1210), balances()[roles[ledger.RoleDebtors]], "paid twice: the customer is owed 12.10")

	require.ErrorIs(t, svc.Merge(ctx, paydedupe.OnInvoice, inv.ID, importID, ruleID), paydedupe.ErrMergeKeepBank,
		"the one booked on an account stays")
	require.NoError(t, svc.Merge(ctx, paydedupe.OnInvoice, inv.ID, ruleID, importID))

	for _, e := range outbox.Events {
		if e.Subject == "invoices.payment.deleted" {
			typ := posting.InvoicePayment
			require.NoError(t, poster.Sync(ctx, typ, e.Payload["entity_id"].(string)))
		}
	}
	after := balances()
	var total int64
	for _, v := range after {
		total += v
	}
	assert.Zero(t, total, "the journal balances")
	assert.Zero(t, after[roles[ledger.RoleDebtors]], "paid once")
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		got, err := invRepo.Get(ctx, inv.ID)
		require.NoError(t, err)
		require.Len(t, got.Payments, 1)
		refs, err := store.RefsOf(ctx, paydedupe.InvoiceEntity, []string{ruleID})
		require.NoError(t, err)
		assert.Len(t, refs[ruleID], 2, "the import's id moved onto the payment kept")
		var reversed int
		require.NoError(t, tx(ctx).Raw(`SELECT count(*) FROM journal_entries e JOIN journal_entries r ON r.reverses_entry_id = e.id
			WHERE e.source_type = 'invoice_payment' AND e.source_id = ?`, importID).Scan(&reversed).Error)
		assert.Equal(t, 1, reversed, "the removed payment's entry is reversed, not deleted")
		return nil
	}))
	pairs, err = svc.Suspected(ctx)
	require.NoError(t, err)
	assert.Empty(t, pairs)
}

func TestPaymentDedupe_SuspectsIsQuickOnManyPayments(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	n := volume(50000, 2000)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error, q) }
		exec(`INSERT INTO invoices (tenant_id, number, status, currency, issue_date, due_date, external, bill_to_name)
			SELECT ?, '2026-' || lpad(g::text, 6, '0'), 'issued', 'EUR', DATE '2026-01-01' + (g % 300), DATE '2026-02-01' + (g % 300), FALSE, 'Example'
			FROM generate_series(1, ?) g`, tid, n)
		// Two part payments on every invoice (2n payments), dated a
		// week apart; every thousandth invoice's second one recorded twice.
		exec(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor)
			SELECT tenant_id, id, issue_date, 500 FROM invoices
			UNION ALL SELECT tenant_id, id, issue_date + 7, 500 FROM invoices`)
		exec(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor)
			SELECT tenant_id, id, issue_date + 8, 500 FROM invoices WHERE right(number, 3) = '000'`)
		exec(`ANALYZE invoice_payments`)
		return nil
	}))
	store := repositories.NewPaymentDedupeRepo(db)
	start := time.Now()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		ids, err := store.Suspects(ctx, paydedupe.OnInvoice, 200)
		require.NoError(t, err)
		assert.Len(t, ids, n/1000)
		none, err := store.Suspects(ctx, paydedupe.OnIncoming, 200)
		require.NoError(t, err)
		assert.Empty(t, none)
		var plan []string
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT count(*) FROM invoice_payments WHERE invoice_id = ?`, ids[0]).Scan(&plan).Error)
		assert.Contains(t, strings.Join(plan, "\n"), "invoice_payments_invoice_idx")
		return nil
	}))
	assertNotSlow(t, time.Since(start), 3*time.Second)
}
