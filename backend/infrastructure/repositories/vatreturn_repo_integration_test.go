//go:build integration

package repositories_test

import (
	"context"
	"github.com/google/uuid"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	vatapp "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type vatLayout struct{ svc *periodsapp.Service }

func (l vatLayout) LayOut(ctx context.Context) error { _, err := l.svc.Overview(ctx); return err }

func TestVATReturn_boxesFilingLockAndCorrection(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	c := seedJournalChart(t, gdb, ctx, tid)
	var payable, input, debtors string
	codes := map[string]string{}
	invoiceDE, invoiceNoVAT := "", ""
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		add := func(code, name, typ, role string) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role) VALUES (?, ?, ?, ?, 9, ?) RETURNING id`,
				tid, code, name, typ, role).Scan(&id).Error)
			return id
		}
		payable = add("1610", "VAT owed", "current_liabilities", "vat_payable")
		input = add("1620", "VAT to reclaim", "current_assets", "input_vat")
		debtors = add("1300", "Debtors", "current_assets", "debtors")
		for key, def := range map[string][3]string{
			"sales_high": {"sales", `["1a"]`, ""}, "sales_eu": {"sales", `["3b"]`, ""}, "sales_eu_services": {"sales", `["3b"]`, ""},
			"purchase_eu_high": {"purchase", `["4b","5b"]`, ""}, "oss_de_standard": {"sales", `[]`, "DE"},
		} {
			var id string
			var country any
			if def[2] != "" {
				country = def[2]
			}
			require.NoError(t, tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position, country)
				VALUES (?, ?, ?, ?, 2100, ?::jsonb, TRUE, 0, ?) RETURNING id`, tid, key, key, def[0], def[1], country).Scan(&id).Error)
			codes[key] = id
		}
		require.NoError(t, tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, bill_to_country, bill_to_vat_number)
			VALUES (?, 'EUR', 'issued', '2026-0001', '2026-02-01', '2026-03-01', 'DE', 'DE 123456789') RETURNING id`, tid).Scan(&invoiceDE).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, bill_to_country, bill_to_vat_number)
			VALUES (?, 'EUR', 'issued', '2026-0002', '2026-02-02', '2026-03-02', 'DE', '') RETURNING id`, tid).Scan(&invoiceNoVAT).Error)
		return tx(ctx).Exec(`INSERT INTO chart_setups (tenant_id, set_up_at) VALUES (?, '2026-01-01')`, tid).Error
	}))

	journalRepo := repositories.NewJournalRepo(gdb)
	periodsRepo := repositories.NewPeriodsRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	out := &eventrecordtest.Outbox{}
	poster := journalapp.NewPoster(journalRepo, ledgerRepo, periodsRepo, out)
	now := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	periodsSvc := periodsapp.NewService(periodsapp.Deps{DB: gdb, Store: periodsRepo, Poster: poster, Entries: journalRepo, Chart: ledgerRepo,
		Outbox: out, Now: func() time.Time { return now }})
	store := repositories.NewVATReturnRepo(gdb)
	svc := vatapp.NewService(vatapp.Deps{DB: gdb, Store: store, OSS: store, Layout: vatLayout{periodsSvc}, Codes: repositories.NewVATCodeRepo(gdb),
		Profile: repositories.NewCompanyProfileRepo(gdb), Checks: repositories.NewLookupRepo(), Outbox: out, Now: func() time.Time { return now }})

	code := func(k string) *string { s := codes[k]; return &s }
	post := func(d journal.Draft) *journal.Entry {
		var e *journal.Entry
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var err error
			e, err = poster.Post(ctx, d)
			return err
		}))
		return e
	}
	src := func(id string, v int) *journal.Source {
		return &journal.Source{Type: "sales_invoice", ID: id, Version: v}
	}
	// Q1: a home sale of 1000.00 + 210.00 VAT ...
	first := post(journal.Draft{Kind: journal.KindAuto, Date: jday(2, 1), Source: src(invoiceNoVAT, 1), Lines: []journal.Line{
		{AccountID: debtors, AmountMinor: 121000}, {AccountID: c.sales, AmountMinor: -100000, VATCodeID: code("sales_high")},
		{AccountID: payable, AmountMinor: -21000, VATCodeID: code("sales_high")}}})
	// ... an EU business sale of 500.00 (goods) and 120.00 (services) ...
	post(journal.Draft{Kind: journal.KindAuto, Date: jday(2, 1), Source: src(invoiceDE, 1), Lines: []journal.Line{
		{AccountID: debtors, AmountMinor: 62000}, {AccountID: c.sales, AmountMinor: -50000, VATCodeID: code("sales_eu")},
		{AccountID: c.sales, AmountMinor: -12000, VATCodeID: code("sales_eu_services")}}})
	// ... an EU purchase of 200.00 with 42.00 VAT owed and reclaimed ...
	post(journal.Draft{Kind: journal.KindManual, Date: jday(3, 5), Lines: []journal.Line{
		{AccountID: c.rent, AmountMinor: 20000, VATCodeID: code("purchase_eu_high")}, {AccountID: input, AmountMinor: 4200, VATCodeID: code("purchase_eu_high")},
		{AccountID: payable, AmountMinor: -4200, VATCodeID: code("purchase_eu_high")}, {AccountID: c.bank, AmountMinor: -20000}}})
	// ... and an OSS sale to Germany, not on the home return.
	post(journal.Draft{Kind: journal.KindManual, Date: jday(3, 6), Lines: []journal.Line{
		{AccountID: c.bank, AmountMinor: 11900}, {AccountID: c.sales, AmountMinor: -10000, VATCodeID: code("oss_de_standard")},
		{AccountID: payable, AmountMinor: -1900, VATCodeID: code("oss_de_standard")}}})

	list, err := svc.Returns(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2, "Q1 and Q2 laid out")
	q1 := list[1]
	assert.Equal(t, vatapp.Due, q1.Status)
	assert.Equal(t, vatreturn.Amounts{Turnover: 1000, VAT: 210}, q1.Boxes[vatreturn.Box1a])
	assert.Equal(t, vatreturn.Amounts{Turnover: 620}, q1.Boxes[vatreturn.Box3b])
	assert.Equal(t, vatreturn.Amounts{Turnover: 200, VAT: 42}, q1.Boxes[vatreturn.Box4b])
	assert.Equal(t, int64(42), q1.Boxes.Reclaim())
	assert.Equal(t, int64(210), q1.Boxes.Payable())

	boxLines := func(q vatreturn.LineQuery) vatreturn.LinePage {
		if q.Page == 0 {
			q.Page, q.PerPage = 1, 50
		}
		p, err := svc.BoxLines(ctx, q1.Period.ID, q)
		require.NoError(t, err)
		return p
	}
	lines := boxLines(vatreturn.LineQuery{Box: vatreturn.Box1a})
	require.Len(t, lines.Lines, 2, "turnover and VAT lines")
	assert.Equal(t, 2, lines.Total)
	assert.Zero(t, lines.Cancelled)
	assert.Equal(t, "sales_invoice", lines.Lines[0].SourceType)
	assert.Len(t, boxLines(vatreturn.LineQuery{Box: vatreturn.Box5b}).Lines, 1, "input VAT only")

	// An entry reversed in the same period cancels out: left out, unless
	// asked for, and paged in a fixed order.
	wrong := post(journal.Draft{Kind: journal.KindManual, Date: jday(2, 3), Lines: []journal.Line{
		{AccountID: debtors, AmountMinor: 1210}, {AccountID: c.sales, AmountMinor: -1000, VATCodeID: code("sales_high")},
		{AccountID: payable, AmountMinor: -210, VATCodeID: code("sales_high")}}})
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, err := poster.Reverse(ctx, wrong.ID, jday(2, 4))
		return err
	}))
	lines = boxLines(vatreturn.LineQuery{Box: vatreturn.Box1a})
	require.Len(t, lines.Lines, 2)
	assert.Equal(t, first.ID, lines.Lines[0].EntryID)
	assert.Equal(t, 2, lines.Total)
	assert.Equal(t, 4, lines.Cancelled)
	all := boxLines(vatreturn.LineQuery{Box: vatreturn.Box1a, IncludeCancelled: true})
	require.Len(t, all.Lines, 6)
	assert.Equal(t, 6, all.Total)
	second := boxLines(vatreturn.LineQuery{Box: vatreturn.Box1a, IncludeCancelled: true, Page: 2, PerPage: 4})
	assert.Equal(t, all.Lines[4:], second.Lines)
	assert.Equal(t, 6, second.Total)

	icp, err := svc.ICP(ctx, q1.Period.ID)
	require.NoError(t, err)
	require.Len(t, icp.Lines, 1)
	assert.Equal(t, vatreturn.ICPLine{Country: "DE", VATNumber: "DE123456789", Goods: 500, Services: 120}, icp.Lines[0])
	assert.Empty(t, icp.Missing)
	assert.Empty(t, icp.Checks, "never checked with VIES")

	// A VIES answer kept for the number shows on the listing.
	de, err := lookups.ParseVATNumber("DE123456789")
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return repositories.NewLookupRepo().SaveCheck(ctx, lookups.NewVATCheck(tenant.IDFromContext(ctx), de, lookups.VIESAnswer{Valid: true}, now))
	}))
	icp, err = svc.ICP(ctx, q1.Period.ID)
	require.NoError(t, err)
	require.Contains(t, icp.Checks, "DE123456789")
	assert.True(t, icp.Checks["DE123456789"].Valid)

	sales, err := func() (int64, error) {
		var n int64
		err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var err error
			n, err = store.DistanceSales(ctx, "NL", []string{"DE", "NL"}, jday(1, 1), jday(12, 31))
			return err
		})
		return n, err
	}()
	require.NoError(t, err)
	assert.Equal(t, int64(100000), sales, "the consumer invoice to Germany")

	// Filing locks the period.
	filed, err := svc.File(ctx, q1.Period.ID)
	require.NoError(t, err)
	assert.Equal(t, vatapp.Filed, filed.Status)
	assert.ErrorIs(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, err := poster.Post(ctx, journal.Draft{Kind: journal.KindManual, Date: jday(3, 31), Lines: []journal.Line{
			{AccountID: c.bank, AmountMinor: 100}, {AccountID: c.sales, AmountMinor: -100}}})
		return err
	}), periods.ErrLocked)
	_, err = svc.File(ctx, q1.Period.ID)
	assert.ErrorIs(t, err, vatreturn.ErrAlreadyFiled)

	// The home sale changes after filing: reversed and posted again in Q2.
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, err := poster.Reverse(ctx, first.ID, jday(4, 2))
		return err
	}))
	post(journal.Draft{Kind: journal.KindAuto, Date: jday(4, 2), Source: src(invoiceNoVAT, 2), Lines: []journal.Line{
		{AccountID: debtors, AmountMinor: 1331000}, {AccountID: c.sales, AmountMinor: -1100000, VATCodeID: code("sales_high")},
		{AccountID: payable, AmountMinor: -231000, VATCodeID: code("sales_high")}}})

	q1Changed := func() bool {
		l, err := svc.Returns(ctx)
		require.NoError(t, err)
		require.Equal(t, q1.Period.ID, l[1].Period.ID)
		assert.Nil(t, l[1].Correction, "the list leaves the correction to the period's page")
		return l[1].Changed
	}
	lines = boxLines(vatreturn.LineQuery{Box: vatreturn.Box1a, Correction: true})
	assert.Len(t, lines.Lines, 4, "the reversal shows: its entry is in the filed return, not in the correction")
	assert.Zero(t, lines.Cancelled)
	assert.True(t, q1Changed(), "the list flags the changed filed period")
	r, err := svc.Return(ctx, q1.Period.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(210), r.Boxes[vatreturn.Box1a].VAT, "filed boxes stay")
	assert.True(t, r.Changed)
	require.NotNil(t, r.Correction)
	assert.Equal(t, 2, r.Correction.Entries)
	assert.Equal(t, vatreturn.Amounts{Turnover: 10000, VAT: 2100}, r.Correction.Boxes[vatreturn.Box1a])
	assert.True(t, r.Correction.NeedsSuppletie)

	q2, err := svc.Return(ctx, list[0].Period.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(2100), q2.Boxes[vatreturn.Box1a].VAT, "until corrected, the change counts in Q2")

	_, err = svc.FileCorrection(ctx, q1.Period.ID)
	require.NoError(t, err)
	q2, err = svc.Return(ctx, list[0].Period.ID)
	require.NoError(t, err)
	assert.True(t, q2.Boxes.Empty(), "a filed correction takes its entries out of Q2")
	r, err = svc.Return(ctx, q1.Period.ID)
	require.NoError(t, err)
	assert.Nil(t, r.Correction)
	require.Len(t, r.Period.Corrects, 1)
	assert.False(t, q1Changed(), "a filed correction clears the flag")

	// A late invoice dated in Q1, first posted after Q1 was filed: booked
	// in Q2 with its own date, so it corrects Q1 and leaves the filing be.
	late := post(journal.Draft{Kind: journal.KindAuto, Date: jday(4, 3), DocumentDate: jday(3, 20), Source: src(uuid.NewString(), 1),
		Lines: []journal.Line{{AccountID: debtors, AmountMinor: 12100}, {AccountID: c.sales, AmountMinor: -10000, VATCodeID: code("sales_high")},
			{AccountID: payable, AmountMinor: -2100, VATCodeID: code("sales_high")}}})
	r, err = svc.Return(ctx, q1.Period.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(210), r.Boxes[vatreturn.Box1a].VAT, "the filed return stays as filed")
	require.NotNil(t, r.Correction, "the late invoice corrects Q1")
	assert.True(t, q1Changed(), "so does a late invoice")
	assert.Equal(t, 1, r.Correction.Entries)
	assert.Equal(t, vatreturn.Amounts{Turnover: 100, VAT: 21}, r.Correction.Boxes[vatreturn.Box1a])
	lines = boxLines(vatreturn.LineQuery{Box: vatreturn.Box1a, Correction: true})
	require.Len(t, lines.Lines, 2)
	assert.Equal(t, late.ID, lines.Lines[0].EntryID)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		got, err := journalRepo.Get(ctx, late.ID)
		require.NoError(t, err)
		assert.Equal(t, jday(3, 20), got.DocumentDate)
		require.NotNil(t, got.CorrectsVATPeriod)
		assert.Equal(t, q1.Period.ID, got.CorrectsVATPeriod.ID)
		assert.Equal(t, jday(1, 1), got.CorrectsVATPeriod.Start)
		assert.Equal(t, jday(3, 31), got.CorrectsVATPeriod.End)
		return nil
	}))
	_, err = svc.FileCorrection(ctx, q1.Period.ID)
	require.NoError(t, err)

	// Filings are kept as filed.
	assert.Error(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE vat_periods SET filed_boxes = '{}' WHERE id = ?`, q1.Period.ID).Error
	}))
	assert.Error(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`DELETE FROM vat_corrections`).Error
	}))

	// OSS: the German sale per country and rate; filing a quarter once.
	ov, err := svc.OSS(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, ov.Quarters)
	q1oss := ov.Quarters[1]
	require.Len(t, q1oss.Lines, 1)
	assert.Equal(t, vatreturn.OSSLine{Country: "DE", RateBasisPoints: 2100, BaseMinor: 10000, VATMinor: 1900}, q1oss.Lines[0])
	assert.NotEmpty(t, ov.Rates, "missing OSS codes added")
	_, err = svc.FileOSS(ctx, jday(1, 1))
	require.NoError(t, err)
	_, err = svc.FileOSS(ctx, jday(1, 1))
	assert.ErrorIs(t, err, vatreturn.ErrOSSFiled)

	// Rate change: a posted code is retired, a new one takes its key.
	changed, err := svc.SetOSSRate(ctx, codes["oss_de_standard"], 1900)
	require.NoError(t, err)
	assert.NotEqual(t, codes["oss_de_standard"], changed.ID)
	assert.Equal(t, "oss_de_standard", changed.Key)
	assert.Equal(t, "DE 19%", changed.Name)

	_, err = svc.SetOSSRegistered(ctx, true)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		home, active, err := svc.OSSFor(ctx)
		assert.Equal(t, "NL", home)
		assert.True(t, active)
		return err
	}))
}
