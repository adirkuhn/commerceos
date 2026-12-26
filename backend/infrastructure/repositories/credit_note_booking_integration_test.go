//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A supplier's credit note, typed in positive, is booked the other way
// round: the cost and the purchase VAT credited, the creditors debited, so
// the VAT return reclaims less. The money the supplier pays back clears
// the creditors.
func TestCreditNote_Integration_BookedReversed(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	setups := repositories.NewLedgerSetupRepo(gdb)
	settingsRepo := repositories.NewTenantSettingsRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	bankRepo := repositories.NewBankingRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	svc := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: repositories.NewInvoiceRepo(gdb),
		Documents: docRepo, Bank: bankRepo, Matches: bankRepo, Outbox: outbox,
	})

	roles := map[ledger.Role]string{}
	var docID, expense string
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
		sup := &suppliersDomain.Supplier{TenantID: tid, Name: "Exemplo Lda", Status: suppliersDomain.SupplierStatusActive, CreatedAt: day, UpdatedAt: day}
		require.NoError(t, repositories.NewSupplierRepo(gdb).Create(ctx, sup))
		var s incomingSeed
		s.supplierID = sup.ID
		raw := func(q string, out *string, args ...any) {
			require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error, q)
		}
		raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points, boxes) VALUES (?, '21%', 'purchase', 2100, '["5b"]') RETURNING id`, &s.vatID, tid)
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '4999', 'Returns test', 'expenses') RETURNING id`, &s.expense, tid)
		expense = s.expense

		d, err := incoming.New(tid, incoming.CreditNote, "EUR", day)
		require.NoError(t, err)
		require.NoError(t, d.Revise(incoming.Input{SupplierID: &s.supplierID, Reference: "NC EX1/0012", CorrectsReference: "FT EX1/0099",
			DocumentDate: &day, Currency: "EUR",
			Lines: []incoming.Line{{Description: "Returned", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: &s.vatID,
				VATRateBasisPoints: 2100, LedgerAccountID: &s.expense}}}, day))
		require.NoError(t, docRepo.Create(ctx, d))
		require.NoError(t, d.Book(day))
		require.NoError(t, docRepo.Update(ctx, d))
		docID = d.ID

		got, err := docRepo.Get(ctx, d.ID)
		require.NoError(t, err)
		p, err := got.NewPayment(day, got.Settlement(day).Balance, "paid back", day)
		require.NoError(t, err)
		p.CreatedAt = day
		require.NoError(t, docRepo.AddPayment(ctx, &p))
		return nil
	}))

	n, err := svc.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Zero(t, n, "no posting problems")

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		doc, err := docRepo.Get(ctx, docID)
		require.NoError(t, err)
		assert.Equal(t, incoming.StatePaid, doc.Settlement(day).State)
		require.Len(t, doc.Payments, 1)
		assert.Equal(t, int64(-12100), doc.Payments[0].AmountMinor, "money received")

		e, err := journalRepo.LatestBySource(ctx, string(posting.IncomingDocument), docID)
		require.NoError(t, err)
		require.NotNil(t, e)
		sums := map[string]int64{}
		for _, l := range e.Lines {
			sums[l.AccountID] += l.AmountMinor
		}
		assert.Equal(t, int64(-10000), sums[expense], "cost credited")
		assert.Equal(t, int64(-2100), sums[roles[ledger.RoleInputVAT]], "purchase VAT credited")
		assert.Equal(t, int64(12100), sums[roles[ledger.RoleCreditors]], "creditors debited")

		pay, err := journalRepo.LatestBySource(ctx, string(posting.IncomingPayment), doc.Payments[0].ID)
		require.NoError(t, err)
		require.NotNil(t, pay)
		for _, l := range pay.Lines {
			if l.AccountID == roles[ledger.RoleCreditors] {
				assert.Equal(t, int64(-12100), l.AmountMinor, "the payment back clears the creditors")
			}
		}

		rows, err := repositories.NewVATReturnRepo(gdb).Rows(ctx, day.AddDate(0, 0, -19), day.AddDate(0, 0, 10))
		require.NoError(t, err)
		assert.Equal(t, int64(-2100), vatreturn.Compute(rows)[vatreturn.Box5b].VAT, "less VAT to reclaim")
		return nil
	}))
}
