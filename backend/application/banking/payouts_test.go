package banking_test

import (
	"context"
	"fmt"
	"os"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
)

// memPayouts keeps provider payouts in memory.
type memPayouts struct {
	repo *memRepo
	all  map[string]banking.ProviderPayout
}

func (m *memPayouts) KnownPayouts(_ context.Context, accountID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range m.all {
		for _, id := range ids {
			if p.AccountID == accountID && p.ExternalID == id {
				out[id] = p.ID
			}
		}
	}
	return out, nil
}

func (m *memPayouts) AddPayouts(_ context.Context, ps []banking.ProviderPayout) error {
	for i := range ps {
		ps[i].ID = m.repo.next("po")
		for j := range ps[i].Lines {
			ps[i].Lines[j].ID, ps[i].Lines[j].PayoutID = m.repo.next("line"), ps[i].ID
		}
		m.all[ps[i].ID] = ps[i]
	}
	return nil
}

func (m *memPayouts) ListPayouts(_ context.Context, accountID string, page, perPage int) ([]banking.PayoutSummary, int, error) {
	var out []banking.PayoutSummary
	for _, p := range m.all {
		if p.AccountID == accountID {
			s := banking.PayoutSummary{ProviderPayout: p, Totals: p.Totals()}
			s.Lines = nil
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PaidOn.After(out[j].PaidOn) })
	return out, len(out), nil
}

func (m *memPayouts) GetPayout(_ context.Context, id string) (*banking.ProviderPayout, error) {
	p, ok := m.all[id]
	if !ok {
		return nil, banking.ErrProviderPayoutNotFound
	}
	return &p, nil
}

func (m *memPayouts) PayoutsByIDs(_ context.Context, ids []string) ([]banking.ProviderPayout, error) {
	var out []banking.ProviderPayout
	for _, id := range ids {
		if p, ok := m.all[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memPayouts) ImportPayouts(_ context.Context, importID string) ([]string, error) {
	var out []string
	for _, p := range m.all {
		if p.ImportID != nil && *p.ImportID == importID {
			out = append(out, p.ID)
		}
	}
	sort.Strings(out)
	return out, nil
}

// dropImport is DeleteImport's cascade onto payouts.
func (m *memPayouts) dropImport(importID string) {
	for id, p := range m.all {
		if p.ImportID != nil && *p.ImportID == importID {
			delete(m.all, id)
		}
	}
}

type payoutDeps struct {
	deps
	payouts *memPayouts
}

func setupPayouts(t *testing.T) (*bankingapp.Service, payoutDeps) {
	svc, d := setup(t)
	p := &memPayouts{repo: d.repo, all: map[string]banking.ProviderPayout{}}
	return svc.WithPayouts(p), payoutDeps{deps: d, payouts: p}
}

func stripeAccount(t *testing.T, svc *bankingapp.Service) *banking.Summary {
	t.Helper()
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Card payments", Kind: banking.KindPaymentProvider,
		Provider: banking.ProviderStripe, Currency: "EUR", Active: true})
	require.NoError(t, err)
	return a
}

// twoPayouts is a made-up Stripe report: two payouts with payments, a
// refund, a chargeback and fees.
const twoPayouts = "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,net,reporting_category,description\n" +
	"po_T1,2026-11-04 00:00:00,txn_1,2026-11-01 10:00:00,eur,100.00,1.65,98.35,charge,Order 1\n" +
	"po_T1,2026-11-04 00:00:00,txn_2,2026-11-02 10:00:00,eur,-20.00,0.00,-20.00,refund,Refund\n" +
	"po_T2,2026-11-11 00:00:00,txn_3,2026-11-08 10:00:00,eur,80.00,1.37,78.63,charge,Order 2\n" +
	"po_T2,2026-11-11 00:00:00,txn_4,2026-11-09 10:00:00,eur,-30.00,15.00,-45.00,dispute,Chargeback\n"

func TestImportPayouts_StoresEachPayoutOnceWithItsTotals(t *testing.T) {
	svc, d := setupPayouts(t)
	a := stripeAccount(t, svc)

	got, err := svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Name: "payouts.csv", Data: []byte(twoPayouts)})
	require.NoError(t, err)
	assert.Equal(t, 2, got.Added)
	assert.Zero(t, got.Known)
	assert.Equal(t, string(bankfile.StripePayouts), got.Import.Format)
	require.Len(t, got.Payouts, 2)
	first := got.Payouts[0]
	assert.NotEmpty(t, first.ID)
	assert.Equal(t, "po_T1", first.ExternalID)
	assert.Equal(t, banking.PayoutTotals{ChargesMinor: 10000, RefundsMinor: -2000, FeesMinor: 165, NetMinor: 7835, Lines: 2}, first.Totals)
	assert.Equal(t, banking.PayoutTotals{ChargesMinor: 8000, DisputesMinor: -3000, FeesMinor: 1637, NetMinor: 3363, Lines: 2}, got.Payouts[1].Totals)
	assert.Equal(t, []string{"bank.provider_payout.imported", "bank.provider_payout.imported", "bank.statement.imported"},
		d.outbox.Subjects()[1:])

	d.outbox.Events = nil
	again, err := svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Data: []byte(twoPayouts)})
	require.NoError(t, err)
	assert.Zero(t, again.Added, "reading the same report again adds nothing")
	assert.Equal(t, 2, again.Known)
	assert.Equal(t, first.ID, again.Payouts[0].ID)
	assert.Len(t, d.payouts.all, 2)
	assert.Equal(t, []string{"bank.statement.imported"}, d.outbox.Subjects())
	for _, e := range d.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "payouts.csv", "no file names in events")
	}

	list, total, err := svc.ListProviderPayouts(shopCtx(), a.ID, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Equal(t, "po_T2", list[0].ExternalID)
	one, err := svc.GetProviderPayout(shopCtx(), first.ID)
	require.NoError(t, err)
	assert.Len(t, one.Lines, 2)
}

func TestImportPayouts_Refused(t *testing.T) {
	svc, _ := setupPayouts(t)
	bank, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	_, err = svc.ImportPayouts(shopCtx(), bank.ID, bankingapp.Upload{Data: []byte(twoPayouts)})
	assert.ErrorIs(t, err, banking.ErrPayoutsNotProvider)

	a := stripeAccount(t, svc)
	_, err = svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Data: []byte("a;b\n1;2\n")})
	assert.ErrorIs(t, err, banking.ErrPayoutsNeedMapping)
	_, err = svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Data: []byte("automatic_payout_id,balance_transaction_id\npo,txn\n")})
	assert.ErrorIs(t, err, banking.ErrPayoutsUnreadable)
	_, err = svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Data: []byte(
		"automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,reporting_category\n" +
			"po_1,2026-11-04,txn_1,2026-11-01,usd,1.00,0.00,charge\n")})
	assert.ErrorIs(t, err, banking.ErrCurrencyMismatch)
	_, err = svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Data: []byte(
		"automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,reporting_category\n" +
			"po_1,2026-11-04,txn_1,2026-11-01,eur,one,0.00,charge\n")})
	assert.ErrorIs(t, err, banking.ErrRowUnreadable)
	_, err = svc.ImportPayouts(shopCtx(), "nope", bankingapp.Upload{Data: []byte(twoPayouts)})
	assert.ErrorIs(t, err, banking.ErrNotFound)
}

func TestImportPayouts_MappedCSV(t *testing.T) {
	svc, _ := setupPayouts(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Merchant", Kind: banking.KindPaymentProvider,
		Provider: banking.ProviderRevolut, Currency: "EUR", Active: true})
	require.NoError(t, err)
	col := func(i int) *int { return &i }
	require.NoError(t, svc.SaveMapping(shopCtx(), a.ID, bankfile.CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1,
		Date: 1, Amount: col(2), Fee: col(3), Reference: col(4), Payout: col(0)}))
	data := []byte("settlement,date,amount,fee,order\nS1,2026-11-01,25.00,0.40,O-1\nS1,2026-11-02,10.00,0.20,O-2\n")

	got, err := svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Data: data})
	require.NoError(t, err)
	assert.Equal(t, banking.FormatPayoutsCSV, got.Import.Format)
	require.Len(t, got.Payouts, 1)
	assert.Equal(t, int64(3440), got.Payouts[0].Totals.NetMinor)

	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: data}, a.ID)
	assert.ErrorIs(t, err, banking.ErrIsPayoutReport, "a payout mapping does not read statements")
}

func TestStatementImport_RefusesAPayoutReport(t *testing.T) {
	svc, _ := setupPayouts(t)
	a := stripeAccount(t, svc)
	_, err := svc.Import(shopCtx(), bankingapp.Upload{Data: []byte(twoPayouts)}, a.ID)
	assert.ErrorIs(t, err, banking.ErrIsPayoutReport)
	p, err := svc.Preview(shopCtx(), []byte(twoPayouts), a.ID)
	require.NoError(t, err)
	assert.Equal(t, "stripe_payouts", p.Format)
}

func TestUndoImport_ReportsItsPayoutsGone(t *testing.T) {
	svc, d := setupPayouts(t)
	a := stripeAccount(t, svc)
	got, err := svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Data: []byte(twoPayouts)})
	require.NoError(t, err)
	d.outbox.Events = nil

	require.NoError(t, svc.UndoImport(shopCtx(), got.Import.ID))
	d.payouts.dropImport(got.Import.ID)
	assert.Equal(t, []string{"bank.provider_payout.deleted", "bank.provider_payout.deleted", "bank.import.deleted"}, d.outbox.Subjects())
}

func TestPayouts_NotConfigured(t *testing.T) {
	d := deps{repo: newMemRepo(), outbox: &eventrecordtest.Outbox{}}
	svc := bankingapp.NewService(mockDB(t), d.repo, d.outbox)
	_, err := svc.ImportPayouts(shopCtx(), "a", bankingapp.Upload{Data: []byte(twoPayouts)})
	assert.Error(t, err)
	_, _, err = svc.ListProviderPayouts(shopCtx(), "a", 1, 10)
	assert.Error(t, err)
	_, err = svc.GetProviderPayout(shopCtx(), "a")
	assert.Error(t, err)
}

// #329: Revolut's merchant reconciliation statement reads without a
// mapping; the payout it starts in the middle of is skipped, not booked
// short, and reading it again adds nothing.
func TestImportPayouts_RevolutMerchantStatement(t *testing.T) {
	svc, _ := setupPayouts(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Revolut Merchant", Kind: banking.KindPaymentProvider,
		Provider: banking.ProviderRevolut, Currency: "EUR", Active: true})
	require.NoError(t, err)
	data, err := os.ReadFile("../../domain/bankfile/testdata/revolut_merchant_statement.csv")
	require.NoError(t, err)

	p, err := svc.Preview(shopCtx(), data, a.ID)
	require.NoError(t, err)
	assert.Equal(t, "revolut_payouts", p.Format)

	got, err := svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Name: "statement.csv", Data: data})
	require.NoError(t, err)
	assert.Equal(t, "revolut_payouts", got.Import.Format)
	assert.Equal(t, 1, got.Added)
	require.Len(t, got.Payouts, 1)
	assert.Equal(t, "po-2", got.Payouts[0].ExternalID)
	assert.Equal(t, int64(4469), got.Payouts[0].Totals.NetMinor, "what the transfer paid out")
	assert.Equal(t, []banking.SkippedPayout{{ExternalID: "po-1", Currency: "EUR", Reason: banking.SkipIncomplete}}, got.Skipped)

	again, err := svc.ImportPayouts(shopCtx(), a.ID, bankingapp.Upload{Name: "statement.csv", Data: data})
	require.NoError(t, err)
	assert.Equal(t, 0, again.Added)
	assert.Equal(t, 1, again.Known)
}
