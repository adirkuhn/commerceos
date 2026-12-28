//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	incometaxapp "github.com/adirkuhn/commerceos/application/incometax"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	ownersapp "github.com/adirkuhn/commerceos/application/owners"
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A VOF of two partners closes 2025: its profit goes to the partners'
// capital by the split, and Anna's private withdrawals close into hers.
func TestOwners_Integration_close_a_partnerships_year(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	ledgerRepo, journalRepo, periodsRepo := repositories.NewLedgerRepo(s.db), repositories.NewJournalRepo(s.db), repositories.NewPeriodsRepo(s.db)
	repo := repositories.NewOwnersRepo(s.db)
	svc := ownersapp.NewService(ownersapp.Deps{DB: s.db, Store: repo, Chart: ledgerRepo, Years: periodsRepo, Balances: journalRepo, Outbox: s.outbox})
	poster := journalapp.NewPoster(journalRepo, ledgerRepo, periodsRepo, s.outbox)
	years := periodsapp.NewService(periodsapp.Deps{DB: s.db, Store: periodsRepo, Books: repositories.NewBooksStartRepo(s.db), Poster: poster,
		Entries: journalRepo, Chart: ledgerRepo, Outbox: s.outbox, Distribution: svc,
		Now: func() time.Time { return time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC) }})

	require.NoError(t, svc.SetLegalForm(s.ctx, owners.VOF))
	anna, err := svc.CreatePartner(s.ctx, owners.Draft{Name: "Anna"})
	require.NoError(t, err)
	bo, err := svc.CreatePartner(s.ctx, owners.Draft{Name: "Bo"})
	require.NoError(t, err)
	assert.Equal(t, 2, bo.Number)

	var sales string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		chart, err := ledgerRepo.List(ctx)
		require.NoError(t, err)
		sales = ledger.Holder(chart, ledger.RoleSales).ID
		for _, a := range chart {
			if a.ID == anna.CapitalAccountID {
				assert.Equal(t, "BEivKapOnd", a.Taxonomy)
				assert.Equal(t, "Kapitaal Anna", a.Name)
			}
		}
		day := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
		if _, err := poster.Post(ctx, journal.Draft{Kind: journal.KindManual, Date: day, Description: "sales", Lines: []journal.Line{
			{AccountID: s.bankLedger, AmountMinor: 100_000}, {AccountID: sales, AmountMinor: -100_000}}}); err != nil {
			return err
		}
		_, err = poster.Post(ctx, journal.Draft{Kind: journal.KindManual, Date: day, Description: "Anna takes out", Lines: []journal.Line{
			{AccountID: anna.WithdrawalsAccountID, AmountMinor: 7_000}, {AccountID: s.bankLedger, AmountMinor: -7_000}}})
		return err
	}))

	ov, err := years.Overview(s.ctx)
	require.NoError(t, err)
	y25 := ov.Years[0]
	require.Equal(t, 2025, y25.Start.Year())

	p, err := years.ClosingPreview(s.ctx, y25.ID)
	require.NoError(t, err)
	assert.ErrorIs(t, p.Blocked, owners.ErrSplitMissing)

	split, err := svc.SetSplit(s.ctx, y25.ID, []owners.Share{
		{PartnerID: anna.ID, LabourFeeMinor: 20_000, ShareBasisPoints: 5000},
		{PartnerID: bo.ID, ShareBasisPoints: 5000},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(100_000), split.ResultMinor)
	assert.Equal(t, int64(60_000), split.Allocations[0].TotalMinor)
	assert.Equal(t, int64(40_000), split.Allocations[1].TotalMinor)

	_, err = years.Close(s.ctx, y25.ID)
	require.NoError(t, err)

	var bal map[string]int64
	var stored owners.Split
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		cols, err := journalRepo.BalancesOn(ctx, []time.Time{y25.End})
		if err != nil {
			return err
		}
		bal = map[string]int64{}
		for _, b := range cols[0] {
			bal[b.AccountID] = b.DebitMinor - b.CreditMinor
		}
		stored, err = repo.Split(ctx, y25.ID)
		return err
	}))
	assert.Equal(t, int64(-60_000+7_000), bal[anna.CapitalAccountID], "Anna's share less what she took out")
	assert.Equal(t, int64(-40_000), bal[bo.CapitalAccountID])
	assert.Zero(t, bal[anna.WithdrawalsAccountID], "closed into her capital")
	assert.Zero(t, bal[sales])
	assert.Len(t, stored.Shares, 2)

	_, err = svc.SetSplit(s.ctx, y25.ID, split.Split.Shares)
	assert.ErrorIs(t, err, owners.ErrYearClosed)

	// The income-tax page of the closed year: the closing entry is left
	// out of the results, Anna's capital ties to her account.
	taxRepo := repositories.NewIncomeTaxRepo(s.db)
	tax := incometaxapp.NewService(incometaxapp.Deps{DB: s.db, Splits: svc, Store: taxRepo, Settings: taxRepo,
		Assets: repositories.NewFixedAssetRepo(s.db), Chart: ledgerRepo, Books: journalRepo, Outbox: s.outbox})
	r, err := tax.SetCorrections(s.ctx, y25.ID, anna.ID, []incometax.Correction{{Description: "Fines", AmountMinor: 500}})
	require.NoError(t, err)
	assert.Equal(t, int64(100_000), r.Results.ResultMinor)
	assert.Equal(t, r.Balance.AssetsEndMinor, r.Balance.LiabilitiesEndMinor)
	require.Len(t, r.Partners, 2)
	assert.Equal(t, int64(60_500), r.Partners[0].ProfitMinor)
	assert.Equal(t, int64(53_000), r.Partners[0].Capital.EndMinor)
	assert.Equal(t, int64(7_000), r.Partners[0].Capital.WithdrawalsMinor)
	r, err = tax.IncomeTax(s.ctx, y25.ID)
	require.NoError(t, err)
	assert.Equal(t, []incometax.Correction{{Description: "Fines", AmountMinor: 500}}, r.Partners[0].Corrections)

	// The deductions: the app's 2025 figures until the shop sets its own,
	// and what Anna says about her year.
	assert.Equal(t, incometaxapp.ParamsBuiltIn, r.ParamsSource)
	r, err = tax.SetFacts(s.ctx, y25.ID, anna.ID, incometax.Facts{MeetsHours: true, Starter: true})
	require.NoError(t, err)
	assert.Equal(t, int64(212300), r.Partners[0].Deductions.StarterMinor)
	own, _ := incometax.BuiltIn(2025)
	own.SelfEmployedMinor = 100
	own.Sources = []string{"https://example.org/figures"}
	_, err = tax.SetParams(s.ctx, y25.ID, &own)
	require.NoError(t, err)
	_, err = tax.SetKIAExcluded(s.ctx, y25.ID, nil)
	require.NoError(t, err)
	r, err = tax.IncomeTax(s.ctx, y25.ID)
	require.NoError(t, err)
	assert.Equal(t, incometaxapp.ParamsShop, r.ParamsSource)
	assert.Equal(t, int64(100), r.Params.SelfEmployedMinor)
	assert.Equal(t, own.KIA, r.Params.KIA)
	assert.Equal(t, []string{"https://example.org/figures"}, r.Params.Sources)
	assert.Equal(t, incometax.Facts{MeetsHours: true, Starter: true}, r.Partners[0].Facts)
	assert.Equal(t, incometax.Facts{}, r.Partners[1].Facts)
	_, err = tax.SetParams(s.ctx, y25.ID, nil)
	require.NoError(t, err)
	r, err = tax.IncomeTax(s.ctx, y25.ID)
	require.NoError(t, err)
	assert.Equal(t, incometaxapp.ParamsBuiltIn, r.ParamsSource)
	ids := []string{"0b0e7a43-6f43-4d3f-9a43-3f6d1c2b9a01", "0b0e7a43-6f43-4d3f-9a43-3f6d1c2b9a02"}
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		if err := taxRepo.SetKIAExcluded(ctx, y25.ID, ids); err != nil {
			return err
		}
		got, err := taxRepo.YearSettings(ctx, y25.ID)
		require.NoError(t, err)
		assert.Equal(t, ids, got.KIAExcluded)
		assert.Nil(t, got.Params)
		return nil
	}))

	// The partners read back.
	list, err := svc.Partners(s.ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	left := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	got, err := svc.UpdatePartner(s.ctx, bo.ID, owners.Change{LeftOn: &left})
	require.NoError(t, err)
	assert.Equal(t, &left, got.LeftOn)
	_, err = svc.ArchivePartner(s.ctx, bo.ID)
	require.NoError(t, err)
	got, err = svc.Partner(s.ctx, bo.ID)
	require.NoError(t, err)
	assert.NotNil(t, got.ArchivedAt)
	past, err := svc.Split(s.ctx, y25.ID)
	require.NoError(t, err)
	assert.NoError(t, past.Problem)
	assert.Len(t, past.Partners, 2, "the closed year keeps Bo")
	_, err = svc.Partner(s.ctx, "00000000-0000-0000-0000-000000000000")
	assert.ErrorIs(t, err, owners.ErrPartnerNotFound)
}
