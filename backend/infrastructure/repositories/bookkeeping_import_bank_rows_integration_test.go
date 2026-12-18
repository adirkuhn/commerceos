//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestBookkeepingImport_AdoptsTheRowsALiveConnectionBrought: the bank was
// read first; a bookkeeping import of the same period then adds no second
// row for what the bank brought: its links point at the bank's rows, the
// balance counts each transaction once, and two equal rows on both sides
// stay two. A run again changes nothing.
func TestBookkeepingImport_AdoptsTheRowsALiveConnectionBrought(t *testing.T) {
	t.Parallel()
	srv := standInMoneybird(t,
		`{"id": 60, "financial_account_id": 50, "date": "2026-02-10", "amount": "10.0", "message": "Invoice 2026-0001", "contra_account_name": "Example Shop B.V."}`,
		`{"id": 61, "financial_account_id": 50, "date": "2026-02-12", "amount": "-4.5", "contra_account_name": "Bakery"}`,
		`{"id": 62, "financial_account_id": 50, "date": "2026-02-12", "amount": "-4.5", "contra_account_name": "Bakery"}`,
		`{"id": 63, "financial_account_id": 50, "date": "2026-02-20", "amount": "7.0", "contra_account_name": "Someone", "message": "only in the books"}`,
	)
	defer srv.Close()
	now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	shop := newImportShop(t, srv, now)
	repo := repositories.NewBankingRepo(shop.db)
	day := func(d int) time.Time { return time.Date(2026, 2, d, 0, 0, 0, 0, time.UTC) }

	// The live connection's reading, before the import.
	var accountID string
	require.NoError(t, tenant.WithTenant(shop.ctx, shop.db, func(ctx context.Context) error {
		a := bankAccount(t, ctx, repo, shop.tid, banking.AccountInput{Name: "Business", Kind: banking.KindBank,
			IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
		accountID = a.ID
		ts, err := banking.FromFeed(*a, []bankfeed.Transaction{
			{ExternalID: "b1", Currency: "EUR", BookingDate: day(11), AmountMinor: 1000, CounterpartyName: "EXAMPLE SHOP BV", Description: "invoice 2026-0001"},
			{ExternalID: "b2", Currency: "EUR", BookingDate: day(12), AmountMinor: -450, CounterpartyName: "Bakery"},
			{ExternalID: "b3", Currency: "EUR", BookingDate: day(12), AmountMinor: -450, CounterpartyName: "Bakery"},
			{ExternalID: "b4", Currency: "EUR", BookingDate: day(25), AmountMinor: 999, CounterpartyName: "Someone else", Description: "only at the bank"},
		}, now)
		require.NoError(t, err)
		imp := &banking.Import{TenantID: shop.tid, AccountID: a.ID, Format: "api", CreatedAt: now}
		_, err = repo.AddImported(ctx, imp, ts, nil)
		return err
	}))
	bankRows := func() map[string]bool {
		out := map[string]bool{}
		var ids []string
		require.NoError(t, tenant.WithTenant(shop.ctx, shop.db, func(ctx context.Context) error {
			return tx(ctx).Raw(`SELECT id::text FROM bank_transactions WHERE source = 'api'`).Scan(&ids).Error
		}))
		for _, id := range ids {
			out[id] = true
		}
		return out
	}()
	require.Len(t, bankRows, 4)

	_, err := shop.svc.Start(shop.ctx, "good-token", "100")
	require.NoError(t, err)
	require.NoError(t, shop.svc.RunDue(context.Background()))
	st, err := shop.svc.Status(shop.ctx)
	require.NoError(t, err)
	require.Equal(t, mbimport.Done, st.Job.State, "%s %+v", st.Job.LastError, st.Problems)

	assert.Equal(t, 5, shop.count(`SELECT count(*) FROM bank_transactions`), "the bank's four and the one only the books had")
	assert.Equal(t, 1, shop.count(`SELECT count(*) FROM bank_transactions WHERE source = 'manual' AND amount_minor = 700`))
	linked := map[string]bool{}
	for _, src := range []string{"60", "61", "62"} {
		id := shop.value(`SELECT target_id FROM moneybird_import_links WHERE kind = 'financial_mutation' AND source_id = ?`, src)
		assert.True(t, bankRows[id], "transaction %s links to a bank row", src)
		assert.False(t, linked[id], "each bank row taken once")
		linked[id] = true
	}
	assert.Equal(t, 2, shop.count(`SELECT count(*) FROM bank_transactions WHERE amount_minor = -450`), "two equal rows stay two")

	bank := bankingapp.NewService(shop.db, repo, &eventrecordtest.Outbox{})
	sum, err := bank.GetAccount(shop.ctx, accountID)
	require.NoError(t, err)
	assert.Equal(t, int64(1000-450-450+999+700), sum.BalanceMinor, "each transaction counted once")
	adopted := 0
	for _, s := range shop.outbox.Subjects() {
		if s == "bank.transaction.adopted" {
			adopted++
		}
	}
	assert.Equal(t, 3, adopted)

	// Run again: nothing more.
	_, err = shop.svc.Start(shop.ctx, "good-token", "100")
	require.NoError(t, err)
	require.NoError(t, shop.svc.RunDue(context.Background()))
	assert.Equal(t, 5, shop.count(`SELECT count(*) FROM bank_transactions`))
}

// TestBankingRepo_UnclaimedForABookkeepingImport: a row a bookkeeping
// import linked already is not offered to it again.
func TestBankingRepo_UnclaimedForABookkeepingImport(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		a := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
		ts, err := banking.FromFeed(*a, []bankfeed.Transaction{
			{ExternalID: "c1", Currency: "EUR", BookingDate: day, AmountMinor: 100, CounterpartyName: "Shop"},
			{ExternalID: "c2", Currency: "EUR", BookingDate: day, AmountMinor: 200, CounterpartyName: "Shop"},
		}, day)
		require.NoError(t, err)
		added, err := repo.AddImported(ctx, &banking.Import{TenantID: tid, AccountID: a.ID, Format: "api", CreatedAt: day}, ts, nil)
		require.NoError(t, err)
		require.Len(t, added, 2)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id)
			VALUES (?, '100', 'financial_mutation', '1', ?)`, tid, added[0].ID).Error)

		got, err := repo.Unclaimed(ctx, a.ID, banking.Transaction{Source: banking.SourceManual}, day, day)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, added[1].ID, got[0].ID)
		got, err = repo.Unclaimed(ctx, a.ID, banking.Transaction{Source: banking.SourceFile, Format: "csv"}, day, day)
		require.NoError(t, err)
		assert.Len(t, got, 2, "other sources still see both")
		return nil
	}))
}
