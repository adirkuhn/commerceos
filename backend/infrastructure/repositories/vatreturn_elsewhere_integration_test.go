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
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	vatapp "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A shop that moved from another bookkeeping app marks the returns it
// filed there: every period through the chosen one is filed elsewhere in
// one go, keeps the journal's boxes and locks like a filed return.
func TestVATReturn_filedElsewhere(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(tenant.WithUserID(ctx, "33333333-3333-4333-8333-333333333333"), tenant.RoleCustomerOwner)
	c := seedJournalChart(t, gdb, ctx, tid)
	var payable, sales21 string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role)
			VALUES (?, '1610', 'VAT owed', 'current_liabilities', 9, 'vat_payable') RETURNING id`, tid).Scan(&payable).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
			VALUES (?, 'sales_high', 'sales_high', 'sales', 2100, '["1a"]'::jsonb, TRUE, 0) RETURNING id`, tid).Scan(&sales21).Error)
		return tx(ctx).Exec(`INSERT INTO chart_setups (tenant_id, set_up_at) VALUES (?, '2025-10-01')`, tid).Error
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
		Profile: repositories.NewCompanyProfileRepo(gdb), Outbox: out, Now: func() time.Time { return now }})

	post := func(date time.Time, net int64) error {
		return tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			_, err := poster.Post(ctx, journal.Draft{Kind: journal.KindManual, Date: date, Lines: []journal.Line{
				{AccountID: c.bank, AmountMinor: net * 121 / 100}, {AccountID: c.sales, AmountMinor: -net, VATCodeID: &sales21},
				{AccountID: payable, AmountMinor: -net * 21 / 100, VATCodeID: &sales21}}})
			return err
		})
	}
	require.NoError(t, post(time.Date(2025, 11, 15, 0, 0, 0, 0, time.UTC), 100000))
	require.NoError(t, post(jday(2, 3), 50000))

	list, err := svc.Returns(ctx)
	require.NoError(t, err)
	require.Len(t, list, 3, "Q4 2025, Q1 and Q2 2026")
	q2, q1, q4 := list[0].Period, list[1].Period, list[2].Period

	_, err = svc.FileElsewhere(ctx, q2.ID)
	assert.ErrorIs(t, err, vatreturn.ErrPeriodNotOver)
	_, err = svc.FileElsewhere(tenant.WithRole(ctx, tenant.RoleCustomerAdmin), q1.ID)
	assert.ErrorIs(t, err, vatapp.ErrOwnerOnly)

	list, err = svc.FileElsewhere(ctx, q1.ID)
	require.NoError(t, err)
	require.Len(t, list, 3)
	for _, s := range list[1:] {
		assert.Equal(t, vatapp.Filed, s.Status)
		require.NotNil(t, s.Period.Filed)
		assert.True(t, s.Period.Filed.Elsewhere)
		assert.Equal(t, "33333333-3333-4333-8333-333333333333", s.Period.Filed.FiledBy)
	}
	assert.Equal(t, vatreturn.Amounts{Turnover: 1000, VAT: 210}, list[2].Boxes[vatreturn.Box1a], "Q4 keeps the journal's boxes")
	assert.Equal(t, vatreturn.Amounts{Turnover: 500, VAT: 105}, list[1].Boxes[vatreturn.Box1a], "so does Q1")
	assert.Nil(t, list[0].Period.Filed, "Q2 stays open")
	assert.Equal(t, []string{"bookkeeping.vat_return.filed_elsewhere", "bookkeeping.vat_return.filed_elsewhere"},
		out.Subjects()[len(out.Subjects())-2:])
	assert.Equal(t, q4.ID, out.Events[len(out.Events)-2].Payload["entity_id"], "oldest first")

	// Locked like a filed return.
	assert.ErrorIs(t, post(jday(3, 31), 100), periods.ErrLocked)
	require.NoError(t, post(jday(4, 1), 100))
	_, err = svc.FileElsewhere(ctx, q1.ID)
	assert.ErrorIs(t, err, vatreturn.ErrAlreadyFiled)

	// A normal filing is not elsewhere, and the mark is kept as filed.
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return store.File(ctx, q2.ID, vatreturn.Filing{FiledAt: now, Boxes: vatreturn.Whole{}})
	}))
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		ps, err := store.Periods(ctx)
		require.NoError(t, err)
		require.Len(t, ps, 3)
		assert.True(t, ps[0].Filed.Elsewhere)
		assert.False(t, ps[2].Filed.Elsewhere)
		return nil
	}))
	assert.Error(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE vat_periods SET filed_elsewhere = FALSE WHERE id = ?`, q4.ID).Error
	}), "a filed-elsewhere mark is kept")
	assert.Error(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_elsewhere) VALUES (?, '2027-01-01', '2027-03-31', 'quarter', TRUE)`, tid).Error
	}), "only a filed period is filed elsewhere")
}
