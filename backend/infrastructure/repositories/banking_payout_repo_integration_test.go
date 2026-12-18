//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// payoutReport is a made-up Stripe itemized payout reconciliation report.
const payoutReport = "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,net,reporting_category,description,payment_intent_id\n" +
	"po_IT1,2026-11-04 00:00:00,txn_1,2026-11-01 10:00:00,eur,100.00,1.65,98.35,charge,Order 1,pi_1\n" +
	"po_IT1,2026-11-04 00:00:00,txn_2,2026-11-02 10:00:00,eur,-20.00,0.00,-20.00,refund,Refund,pi_1\n" +
	"po_IT2,2026-11-11 00:00:00,txn_3,2026-11-08 10:00:00,eur,80.00,1.37,78.63,charge,Order 2,\n" +
	"po_IT2,2026-11-11 00:00:00,txn_4,2026-11-09 10:00:00,eur,-30.00,15.00,-45.00,dispute,Chargeback,\n" +
	"po_IT2,2026-11-11 00:00:00,txn_5,2026-11-10 10:00:00,eur,-2.00,0.00,-2.00,fee,Radar,\n"

// TestProviderPayouts_ImportListGetUndo reads a payout report into a
// provider account as the RLS-bound app role: each payout once (a second
// reading adds nothing), totals summed from the lines, another shop sees
// none of it, and undoing the import removes its payouts.
func TestProviderPayouts_ImportListGetUndo(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	repo := repositories.NewBankingRepo(db)
	svc := bankingapp.NewService(db, repo, &eventrecordtest.Outbox{}).WithSources(repo).WithPayouts(repo)
	tid, ctx := newTestTenant()
	_, otherCtx := newTestTenant()

	var accountID string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Card payments", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderStripe, Currency: "EUR", Active: true})
		accountID = a.ID
		return nil
	}))

	got, err := svc.ImportPayouts(ctx, accountID, bankingapp.Upload{Name: "report.csv", Data: []byte(payoutReport)})
	require.NoError(t, err)
	assert.Equal(t, 2, got.Added)
	again, err := svc.ImportPayouts(ctx, accountID, bankingapp.Upload{Name: "report.csv", Data: []byte(payoutReport)})
	require.NoError(t, err)
	assert.Zero(t, again.Added)
	assert.Equal(t, 2, again.Known)

	list, total, err := svc.ListProviderPayouts(ctx, accountID, 1, 50)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	assert.Equal(t, "po_IT2", list[0].ExternalID, "latest first")
	assert.Equal(t, banking.PayoutTotals{ChargesMinor: 8000, DisputesMinor: -3000, FeesMinor: 1837, NetMinor: 3163, Lines: 3}, list[0].Totals)
	assert.Equal(t, banking.PayoutTotals{ChargesMinor: 10000, RefundsMinor: -2000, FeesMinor: 165, NetMinor: 7835, Lines: 2}, list[1].Totals)
	page2, _, err := svc.ListProviderPayouts(ctx, accountID, 2, 1)
	require.NoError(t, err)
	require.Len(t, page2, 1)
	assert.Equal(t, "po_IT1", page2[0].ExternalID)

	one, err := svc.GetProviderPayout(ctx, list[1].ID)
	require.NoError(t, err)
	require.Len(t, one.Lines, 2)
	assert.Equal(t, bankfile.PayoutCharge, one.Lines[0].Kind)
	assert.Equal(t, "pi_1", one.Lines[0].PaymentRef)
	assert.Equal(t, int64(165), one.Lines[0].FeeMinor)
	assert.Equal(t, got.Import.ID, *one.ImportID)

	_, err = svc.GetProviderPayout(otherCtx, list[1].ID)
	assert.ErrorIs(t, err, banking.ErrProviderPayoutNotFound, "another shop sees none of it")

	imports, err := svc.ListImports(ctx, accountID)
	require.NoError(t, err)
	require.Len(t, imports, 2)
	assert.Equal(t, "stripe_payouts", imports[0].Format)

	require.NoError(t, svc.UndoImport(ctx, got.Import.ID))
	_, total, err = svc.ListProviderPayouts(ctx, accountID, 1, 50)
	require.NoError(t, err)
	assert.Zero(t, total, "undoing the import removes its payouts")
	back, err := svc.ImportPayouts(ctx, accountID, bankingapp.Upload{Data: []byte(payoutReport)})
	require.NoError(t, err)
	assert.Equal(t, 2, back.Added, "an undone import can be read again")
}

// TestProviderPayouts_MappingKeepsPayoutColumns: a payout mapping keeps
// its payout and fee columns.
func TestProviderPayouts_MappingKeepsPayoutColumns(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	repo := repositories.NewBankingRepo(db)
	tid, ctx := newTestTenant()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Merchant", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderRevolut, Currency: "EUR", Active: true})
		amount, payout, fee := 2, 0, 3
		require.NoError(t, repo.SaveMapping(ctx, a.ID, bankfile.CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1,
			Date: 1, Amount: &amount, Payout: &payout, Fee: &fee}))
		m, err := repo.Mapping(ctx, a.ID)
		require.NoError(t, err)
		require.NotNil(t, m.Payout)
		require.NotNil(t, m.Fee)
		assert.Equal(t, 0, *m.Payout)
		assert.Equal(t, 3, *m.Fee)
		return nil
	}))
}
