//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// distanceShop is a shop with a sales account, a German OSS code and a
// poster to book sales on it.
type distanceShop struct {
	gdb     *gorm.DB
	ctx     context.Context
	tid     string
	chart   journalChart
	payable string
	debtors string
	ossDE   string
	poster  *journalapp.Poster
	store   *repositories.VATReturnRepo
}

func newDistanceShop(t *testing.T) *distanceShop {
	t.Helper()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	s := &distanceShop{gdb: gdb, ctx: ctx, tid: tid, chart: seedJournalChart(t, gdb, ctx, tid)}
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role)
			VALUES (?, '1610', 'VAT owed', 'current_liabilities', 9, 'vat_payable') RETURNING id`, tid).Scan(&s.payable).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role)
			VALUES (?, '1300', 'Debtors', 'current_assets', 9, 'debtors') RETURNING id`, tid).Scan(&s.debtors).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position, country)
			VALUES (?, 'oss_de_standard', 'DE 19%', 'sales', 1900, '[]'::jsonb, TRUE, 0, 'DE') RETURNING id`, tid).Scan(&s.ossDE).Error)
		return tx(ctx).Exec(`INSERT INTO chart_setups (tenant_id, set_up_at) VALUES (?, '2026-01-01')`, tid).Error
	}))
	s.poster = journalapp.NewPoster(repositories.NewJournalRepo(gdb), repositories.NewLedgerRepo(gdb), repositories.NewPeriodsRepo(gdb), &eventrecordtest.Outbox{})
	s.store = repositories.NewVATReturnRepo(gdb)
	return s
}

func (s *distanceShop) invoice(t *testing.T, country, vatNumber string) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(s.ctx, s.gdb, func(ctx context.Context) error {
		return tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, bill_to_country, bill_to_vat_number)
			VALUES (?, 'EUR', 'issued', 'T-' || gen_random_uuid(), '2026-02-01', '2026-03-01', ?, ?) RETURNING id`, s.tid, country, vatNumber).Scan(&id).Error
	}))
	return id
}

func (s *distanceShop) sale(t *testing.T, invoiceID string, version int, date time.Time, net int64) *journal.Entry {
	t.Helper()
	var e *journal.Entry
	require.NoError(t, tenant.WithTenant(s.ctx, s.gdb, func(ctx context.Context) error {
		var err error
		e, err = s.poster.Post(ctx, journal.Draft{Kind: journal.KindAuto, Date: date,
			Source: &journal.Source{Type: "sales_invoice", ID: invoiceID, Version: version}, Lines: []journal.Line{
				{AccountID: s.debtors, AmountMinor: net + net*19/100}, {AccountID: s.chart.sales, AmountMinor: -net, VATCodeID: &s.ossDE},
				{AccountID: s.payable, AmountMinor: -net * 19 / 100, VATCodeID: &s.ossDE}}})
		return err
	}))
	return e
}

func (s *distanceShop) distanceSales(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, tenant.WithTenant(s.ctx, s.gdb, func(ctx context.Context) error {
		var err error
		n, err = s.store.DistanceSales(ctx, "NL", []string{"DE", "NL"}, jday(1, 1), jday(12, 31))
		return err
	}))
	return n
}

func TestDistanceSales_reversedSaleCountsOnce(t *testing.T) {
	t.Parallel()
	s := newDistanceShop(t)
	consumer := s.invoice(t, "de", "")
	business := s.invoice(t, "DE", "DE123456789")
	home := s.invoice(t, "NL", "")

	first := s.sale(t, consumer, 1, jday(2, 1), 10000)
	s.sale(t, business, 1, jday(2, 1), 50000)
	s.sale(t, home, 1, jday(2, 1), 70000)
	assert.Equal(t, int64(10000), s.distanceSales(t), "only the consumer sale to another EU country")

	// The invoice changes: its entry is reversed and booked again.
	require.NoError(t, tenant.WithTenant(s.ctx, s.gdb, func(ctx context.Context) error {
		_, err := s.poster.Reverse(ctx, first.ID, jday(3, 1))
		return err
	}))
	s.sale(t, consumer, 2, jday(3, 1), 12000)
	assert.Equal(t, int64(12000), s.distanceSales(t), "the reversal takes the first booking out")
}

// TestDistanceSales_fastAtVolume guards the query plan: it runs on every
// draft invoice change, so it must stay quick with thousands of invoices.
func TestDistanceSales_fastAtVolume(t *testing.T) {
	t.Parallel()
	s := newDistanceShop(t)
	n := volume(5000, 600)
	require.NoError(t, tenant.WithTenant(s.ctx, s.gdb, func(ctx context.Context) error {
		db := tx(ctx)
		if err := db.Exec(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, bill_to_country, bill_to_vat_number)
			SELECT ?, 'EUR', 'issued', 'T-' || g, '2026-02-01', '2026-03-01', CASE WHEN g % 3 = 0 THEN 'DE' ELSE 'NL' END, ''
			FROM generate_series(1, ?) g`, s.tid, n).Error; err != nil {
			return err
		}
		if err := db.Exec(`INSERT INTO journal_entries (tenant_id, kind, entry_date, description, source_type, source_id, source_version)
			SELECT tenant_id, 'auto', '2026-02-01', '', 'sales_invoice', id, 1 FROM invoices WHERE tenant_id = ?`, s.tid).Error; err != nil {
			return err
		}
		return db.Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor, vat_code_id)
			SELECT e.tenant_id, e.id, p, CASE p WHEN 0 THEN ?::uuid WHEN 1 THEN ?::uuid ELSE ?::uuid END,
				CASE p WHEN 0 THEN 1190 WHEN 1 THEN -1000 ELSE -190 END, CASE WHEN p = 0 THEN NULL ELSE ?::uuid END
			FROM journal_entries e CROSS JOIN generate_series(0, 2) p WHERE e.tenant_id = ?`,
			s.debtors, s.chart.sales, s.payable, s.ossDE, s.tid).Error
	}))

	// The sum reads the shop's sales through indexes: the COALESCE join
	// it replaced could not use one.
	plans := queryPlans(t, s.ctx, s.gdb, func(ctx context.Context) error {
		_, err := s.store.DistanceSales(ctx, "NL", []string{"DE", "NL"}, jday(1, 1), jday(12, 31))
		return err
	})
	assertNoSeqScan(t, plans, "invoices", "journal_entries", "journal_lines")

	start := time.Now()
	for range 10 {
		assert.Equal(t, int64(n/3*1000), s.distanceSales(t))
	}
	// The COALESCE join took about 1.1s here; the indexed one about 0.4s.
	assertNotSlow(t, time.Since(start), 750*time.Millisecond, "10 distance-sales sums over %d invoices", n)
}
