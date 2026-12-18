//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appassets "github.com/adirkuhn/commerceos/application/assets"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ledger"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestFixedAssets_PostThroughTheBooks: a till bought 10 January 2026 for
// 1,200.00 on a receipt whose line went to an expense account is
// made an asset written off over 12 months. On 6 May the books hold the
// move to the asset account and January to April; the register ties to
// the ledger. After the first quarter's VAT return is filed, stretching
// the life to 24 months corrects January to March on the first open day.
// Sold on 30 April for 900.00 with 200.00 written off: a 100.00 loss.
func TestFixedAssets_PostThroughTheBooks(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 5, 6, 9, 0, 0, 0, time.UTC)

	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	setups := repositories.NewLedgerSetupRepo(gdb)
	settingsRepo := repositories.NewTenantSettingsRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	assetRepo := repositories.NewFixedAssetRepo(gdb)
	stock := repositories.NewStockBooksRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	poster := journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox)
	books := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: poster, Entries: journalRepo, Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups,
		Settings: settingsRepo, Invoices: repositories.NewInvoiceRepo(gdb), Documents: docRepo, Bank: repositories.NewBankingRepo(gdb),
		Matches: repositories.NewBankingRepo(gdb), Assets: assetRepo, Outbox: outbox, Now: func() time.Time { return now },
	})
	svc := appassets.NewService(appassets.Deps{DB: gdb, Store: assetRepo, Chart: ledgerRepo, Roles: stock, Setups: setups,
		Settings: settingsRepo, Documents: docRepo, Outbox: outbox, Now: func() time.Time { return now }})

	var costs, bank string
	var doc *incoming.Document
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		plan = append(plan, ledger.Account{Code: "4500", Name: "Small purchases", Type: ledger.Expenses})
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: start}))
		chart, err := ledgerRepo.List(ctx)
		require.NoError(t, err)
		for _, a := range chart {
			switch {
			case a.Code == "4500":
				costs = a.ID
			case a.Role == ledger.RoleBank:
				bank = a.ID
			}
		}
		var vat0 string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, 'None', 'purchase', 0) RETURNING id`,
			tid).Scan(&vat0).Error)
		d := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
		doc = &incoming.Document{TenantID: tid, Kind: incoming.Receipt, Status: incoming.Draft, DocumentDate: &d, Currency: "EUR",
			Reference: "T-1", CreatedAt: now, UpdatedAt: now,
			Lines: []incoming.Line{{Description: "Till", QuantityMilli: 1000, UnitPriceMinor: 120000, VATCodeID: &vat0, LedgerAccountID: &costs}}}
		require.NoError(t, docRepo.Create(ctx, doc))
		require.NoError(t, doc.Book(now))
		return docRepo.Update(ctx, doc)
	}))

	_, err := svc.Create(ctx, appassets.Input{Name: "Till", PurchaseDate: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), Cost: 120000,
		LifeMonths: 12, From: &assets.FromLine{DocumentID: doc.ID}})
	assert.ErrorIs(t, err, assets.ErrAccountsMissing, "no fixed asset accounts yet")
	acc, err := svc.SetUpAccounts(ctx, nil)
	require.NoError(t, err)
	require.True(t, acc.Complete())
	till, err := svc.Create(ctx, appassets.Input{Name: "Till", PurchaseDate: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), Cost: 120000,
		LifeMonths: 12, From: &assets.FromLine{DocumentID: doc.ID}})
	require.NoError(t, err)
	_, err = svc.Create(ctx, appassets.Input{Name: "Twice", PurchaseDate: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), Cost: 1,
		LifeMonths: 1, From: &assets.FromLine{DocumentID: doc.ID}})
	assert.ErrorIs(t, err, assets.ErrLineAlreadyAsset)

	n, err := books.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Zero(t, n, "no posting problems")

	cost, dep, exp := acc.Roles[ledger.RoleFixedAssets].ID, acc.Roles[ledger.RoleAccumulatedDepreciation].ID, acc.Roles[ledger.RoleDepreciation].ID
	balance := func(account string, asOf time.Time) int64 {
		var b int64
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var err error
			b, err = stock.Balance(ctx, account, asOf)
			return err
		}))
		return b
	}
	may := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, int64(120000), balance(cost, may))
	assert.Zero(t, balance(costs, may), "the purchase line's cost moved to the asset")
	assert.Equal(t, int64(-40000), balance(dep, may), "January to April")
	assert.Equal(t, int64(40000), balance(exp, may))

	reg, err := svc.Register(ctx, start, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assert.Equal(t, balance(cost, may), reg.Totals.CostEnd, "the register ties to the asset account")
	assert.Equal(t, -balance(dep, may), reg.Totals.AccumulatedEnd, "and to accumulated depreciation")

	d, err := svc.Get(ctx, till.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, d.Schedule[0].EntryID, "January's entry is linked")
	assert.Empty(t, d.Schedule[4].EntryID, "May is not over")

	// File the first quarter's VAT return: January to March are locked.
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes) VALUES (?, '2026-01-01', '2026-03-31', 'quarter', now(), '{}')`,
			tid).Error
	}))
	in := appassets.Input{Name: "Till", PurchaseDate: till.PurchaseDate, Cost: till.Cost, LifeMonths: 24, From: till.From}
	_, err = svc.Update(ctx, till.ID, in)
	require.NoError(t, err)
	n, err = books.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Equal(t, int64(-20000), balance(dep, may), "four months at 50.00")
	assert.Equal(t, int64(-30000), balance(dep, time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)), "the locked quarter stays as filed")

	// Sold on 30 April for 900.00 into the bank.
	_, err = svc.Dispose(ctx, till.ID, appassets.DisposeInput{On: time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC), Proceeds: 90000, ProceedsAccountID: &bank})
	require.NoError(t, err)
	n, err = books.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Zero(t, n)
	result := acc.Roles[ledger.RoleDisposalResult].ID
	assert.Zero(t, balance(cost, may), "the asset is off the books")
	assert.Zero(t, balance(dep, may))
	assert.Equal(t, int64(90000), balance(bank, may))
	assert.Equal(t, int64(10000), balance(result, may), "1,200 - 200 written off = 1,000; sold for 900: a 100.00 loss")

	// Undo the disposal and delete the asset: the books take everything back.
	_, err = svc.UndoDisposal(ctx, till.ID)
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, till.ID))
	n, err = books.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Zero(t, balance(cost, may))
	assert.Zero(t, balance(dep, may))
	assert.Zero(t, balance(exp, may))
	assert.Equal(t, int64(120000), balance(costs, may), "the purchase is a cost again")

	yes := true
	// An asset bought mid-month whose first month is written off by its days
	// keeps that, and is written off a month longer.
	part, err := svc.Create(ctx, appassets.Input{Name: "Van", PurchaseDate: time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC), Cost: 31000,
		LifeMonths: 10, ProrateFirstMonth: &yes})
	require.NoError(t, err)
	got, err := svc.Get(ctx, part.ID)
	require.NoError(t, err)
	assert.True(t, got.Asset.ProrateFirstMonth)
	require.Len(t, got.Schedule, 11)
	assert.Equal(t, int64(1800), got.Schedule[0].Amount, "18 of 31 days")
}
