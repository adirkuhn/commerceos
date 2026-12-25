//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The payment state of a list is worked out in SQL (#300) while
// invoices.Settlement works it out in Go: these tests hold the two
// together over many generated invoices.

var stateDay = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

// stateRates are VAT rates, an odd one among them: 10000 + 701 does not
// halve, so its rounding takes the other branch of the division.
var stateRates = []int{0, 900, 2100, 701}

// stateQuantities are in thousandths: decimals, below zero, and a half
// (500 x an odd price is half a cent).
var stateQuantities = []int64{1000, 2000, 500, 1500, 333, 2250, 1, 12345, -1000, -500, -1500}

func stateLines(rng *rand.Rand, n int, sign int64) []invoices.Line {
	lines := make([]invoices.Line, n)
	for i := range lines {
		rate := stateRates[rng.IntN(len(stateRates))]
		price := []int64{1, 3, 5, 7, 999, rng.Int64N(5000), -rng.Int64N(800)}[rng.IntN(7)]
		l := invoices.Line{Description: fmt.Sprintf("Item %d", i), VATRateBasisPoints: rate,
			QuantityMilli: sign * stateQuantities[rng.IntN(len(stateQuantities))], UnitPriceMinor: price}
		if rng.IntN(3) == 0 {
			net := sign * (rng.Int64N(6000) - 500)
			vat := net * int64(rate) / 10000
			l.NetMinor, l.VATMinor = &net, &vat
		}
		lines[i] = l
	}
	return lines
}

// stateDue is a due date of yesterday, today, tomorrow or none.
func stateDue(rng *rand.Rand) *time.Time {
	switch rng.IntN(4) {
	case 0:
		return nil
	default:
		d := stateDay.AddDate(0, 0, rng.IntN(3)-1)
		return &d
	}
}

// allowIssuedWithoutDueDate drops, in this test's own database, the check
// that an issued invoice has a due date: Settlement leaves such an
// invoice open, and the SQL must as well.
func allowIssuedWithoutDueDate(t *testing.T, gdb *gorm.DB) {
	t.Helper()
	require.NoError(t, gdb.Exec(`DO $$
DECLARE c text;
BEGIN
	SELECT conname INTO c FROM pg_constraint
	WHERE conrelid = 'invoices'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%due_date IS NOT NULL%';
	EXECUTE format('ALTER TABLE invoices DROP CONSTRAINT %I', c);
END $$`).Error)
}

// seedStateInvoices saves n generated invoices of the tenant in ctx, with
// credit notes (issued and draft) and payments (none, partial, exact,
// over, paid back); customers are the customers to bill.
func seedStateInvoices(t *testing.T, ctx context.Context, db *gorm.DB, rng *rand.Rand, tenantID, prefix string, n int, customers []string) {
	t.Helper()
	repo := repositories.NewInvoiceRepo(db)
	names := []string{"Alpha Bakery", "Beta Cafe", "Gamma Deli"}
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		for i := range n {
			inv := invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "en",
				PricesIncludeTax: rng.IntN(2) == 0, BillTo: invoices.BillTo{Name: names[rng.IntN(len(names))]},
				Reference: fmt.Sprintf("REF-%d", rng.IntN(4)), Lines: stateLines(rng, rng.IntN(6), 1),
				CreatedAt: created.Add(time.Duration(rng.IntN(n)) * time.Second), UpdatedAt: created}
			if len(customers) > 0 && rng.IntN(3) == 0 {
				inv.CustomerID = &customers[rng.IntN(len(customers))]
			}
			if rng.IntN(5) > 0 {
				inv.Status, inv.Number = invoices.Issued, fmt.Sprintf("%s%05d", prefix, i)
				issued := stateDay.AddDate(0, 0, -rng.IntN(4)) // days shared, for the order's ties
				inv.IssueDate, inv.DueDate, inv.External = &issued, stateDue(rng), rng.IntN(6) == 0
			}
			require.NoError(t, repo.Create(ctx, &inv))
			if inv.Status != invoices.Issued || rng.IntN(3) > 0 {
				continue
			}
			for k := range 1 + rng.IntN(2) {
				note := invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "en",
					PricesIncludeTax: rng.IntN(2) == 0, CreditsInvoiceID: &inv.ID, Lines: stateLines(rng, 1+rng.IntN(3), -1),
					CreatedAt: created, UpdatedAt: created}
				if rng.IntN(3) > 0 {
					note.Status, note.Number, note.IssueDate, note.DueDate = invoices.Issued, fmt.Sprintf("C%s%05d-%d", prefix, i, k), &stateDay, &stateDay
				}
				require.NoError(t, repo.Create(ctx, &note))
			}
		}

		all, err := repo.List(ctx, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true, Unlimited: true})
		require.NoError(t, err)
		pay := func(id string, amount int64) {
			if amount != 0 {
				require.NoError(t, repo.AddPayment(ctx, &invoices.Payment{InvoiceID: id, PaidOn: stateDay, AmountMinor: amount}))
			}
		}
		for _, inv := range all {
			owed := inv.Settlement(stateDay).Balance
			switch rng.IntN(6) {
			case 1: // exact
				pay(inv.ID, owed)
			case 2: // partial
				pay(inv.ID, owed/2)
			case 3: // over
				pay(inv.ID, owed+1+rng.Int64N(500))
			case 4: // over, then the difference paid back
				extra := 1 + rng.Int64N(500)
				pay(inv.ID, owed+extra)
				pay(inv.ID, -extra)
			case 5: // paid, then part paid back
				pay(inv.ID, owed)
				pay(inv.ID, -(1 + rng.Int64N(300)))
			}
		}
		return nil
	}))
}

// oldStatePage is the list by state as it was before #300, the oracle: every
// issued invoice read in full, its Settlement worked out, then paged.
func oldStatePage(all []invoices.Invoice, state invoices.PaymentState, today time.Time, page, per int) ([]string, int) {
	var ids []string
	for _, inv := range all {
		if inv.Settlement(today).State == state {
			ids = append(ids, inv.ID)
		}
	}
	if per <= 0 {
		per = 500
	}
	from := min(max(page-1, 0)*per, len(ids))
	return append([]string{}, ids[from:min(from+per, len(ids))]...), len(ids)
}

type stateFixture struct {
	gdb, app         *gorm.DB
	ctx, otherCtx    context.Context
	tenantID         string
	customers, other []string
}

func newStateFixture(t *testing.T, n int) stateFixture {
	t.Helper()
	gdb, dsn := newIntegrationDBAndDSN(t)
	allowIssuedWithoutDueDate(t, gdb)
	f := stateFixture{gdb: gdb, app: newAppRoleDB(t, dsn)}
	var otherID string
	f.tenantID, f.ctx = newTestTenant()
	otherID, f.otherCtx = newTestTenant()
	customers := func(ctx context.Context, tid string) []string {
		var ids []string
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			for _, name := range []string{"Jan", "Piet"} {
				var id string
				require.NoError(t, tx(ctx).Raw(`INSERT INTO customers (tenant_id, email, first_name) VALUES (?, ?, ?) RETURNING id`,
					tid, name+"@example.com", name).Scan(&id).Error)
				ids = append(ids, id)
			}
			return nil
		}))
		return ids
	}
	f.customers, f.other = customers(f.ctx, f.tenantID), customers(f.otherCtx, otherID)
	rng := rand.New(rand.NewPCG(300, 2026))
	seedStateInvoices(t, f.ctx, gdb, rng, f.tenantID, "P-", n, f.customers)
	seedStateInvoices(t, f.otherCtx, gdb, rng, otherID, "P-", n/3, f.other)
	f.crossTenantRows(t, otherID)
	return f
}

// crossTenantRows saves, as the other shop, a payment, a line and an issued
// credit note on invoices of the first shop: rows no read of the first
// shop may count. Saved as the superuser, which RLS does not stop.
func (f stateFixture) crossTenantRows(t *testing.T, otherID string) {
	t.Helper()
	require.NoError(t, f.gdb.Transaction(func(db *gorm.DB) error {
		var ids []string
		require.NoError(t, db.Raw(`SELECT id FROM invoices WHERE tenant_id = ? AND status = 'issued' AND credits_invoice_id IS NULL
			ORDER BY number LIMIT 6`, f.tenantID).Scan(&ids).Error)
		require.Len(t, ids, 6)
		for _, id := range ids[:2] {
			require.NoError(t, db.Exec(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor) VALUES (?, ?, ?, 777)`,
				otherID, id, stateDay).Error)
		}
		for _, id := range ids[2:4] {
			require.NoError(t, db.Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, quantity_milli, unit_price_minor)
				VALUES (?, ?, 99, 1000, 555)`, otherID, id).Error)
		}
		for i, id := range ids[4:] {
			var note string
			require.NoError(t, db.Raw(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, credits_invoice_id)
				VALUES (?, 'EUR', 'issued', ?, ?, ?, ?) RETURNING id`, otherID, fmt.Sprintf("X-%d", i), stateDay, stateDay, id).Scan(&note).Error)
			require.NoError(t, db.Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, quantity_milli, unit_price_minor)
				VALUES (?, ?, 0, -1000, 444)`, otherID, note).Error)
		}
		return nil
	}))
}

func TestInvoiceRepo_StateInSQLMatchesSettlement(t *testing.T) {
	t.Parallel()
	f := newStateFixture(t, 400)
	repo := repositories.NewInvoiceRepo(f.app)

	require.NoError(t, tenant.WithTenant(f.ctx, f.app, func(ctx context.Context) error {
		all, err := repo.List(ctx, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true, Unlimited: true})
		require.NoError(t, err)
		byID := map[string]invoices.Invoice{}
		for _, inv := range all {
			byID[inv.ID] = inv
		}
		seen := map[invoices.PaymentState]int{}
		var noLines, noDue, rounded, credited int
		for _, today := range []time.Time{stateDay.AddDate(0, 0, -1), stateDay, stateDay.AddDate(0, 0, 1)} {
			states, err := repo.SettledStatesForTest(ctx, invoices.Filter{}, today)
			require.NoError(t, err)
			require.Len(t, states, len(all), "every issued invoice, no credit note, no draft, no other shop's")
			for _, s := range states {
				inv, ok := byID[s.ID]
				require.True(t, ok, "an invoice of the shop: %s", s.ID)
				want := inv.Settlement(today)
				require.Equal(t, want.Balance, s.Balance, "balance of %s (%+v)", inv.Number, inv)
				require.Equal(t, string(want.State), s.State, "state of %s on %s", inv.Number, today.Format(time.DateOnly))
				seen[want.State]++
				if today.Equal(stateDay) {
					if len(inv.Lines) == 0 {
						noLines++
					}
					if inv.DueDate == nil {
						noDue++
					}
					if len(inv.CreditNotes) > 0 {
						credited++
					}
					for _, l := range inv.Lines {
						if !l.Copied() && (l.QuantityMilli*l.UnitPriceMinor)%1000 != 0 {
							rounded++
							break
						}
					}
				}
			}
		}
		for _, st := range []invoices.PaymentState{invoices.StateOpen, invoices.StateOverdue, invoices.StatePaid, invoices.StateRefundDue} {
			assert.Positive(t, seen[st], "the generated invoices cover %s", st)
		}
		assert.Positive(t, noLines, "invoices without lines")
		assert.Positive(t, noDue, "invoices without a due date")
		assert.Positive(t, rounded, "invoices with amounts in part cents")
		assert.Positive(t, credited, "invoices with issued credit notes")
		return nil
	}))
}

func TestInvoiceRepo_StatePageIsTheOldListByState(t *testing.T) {
	t.Parallel()
	f := newStateFixture(t, 300)
	repo := repositories.NewInvoiceRepo(f.app)
	yes, no := true, false
	filters := []invoices.Filter{
		{},
		{Query: "alpha"},
		{Query: "REF-1"},
		{CustomerID: f.customers[0]},
		{External: &yes},
		{External: &no, Query: "Beta"},
		{CustomerID: f.other[0]}, // the other shop's customer: nothing
	}
	require.NoError(t, tenant.WithTenant(f.ctx, f.app, func(ctx context.Context) error {
		for _, filter := range filters {
			old := filter
			old.Status, old.WithoutCreditNotes, old.Unlimited = invoices.Issued, true, true
			all, err := repo.List(ctx, old)
			require.NoError(t, err)
			for _, state := range []invoices.PaymentState{invoices.StateOpen, invoices.StateOverdue, invoices.StatePaid, invoices.StateRefundDue} {
				for _, per := range []int{0, 7} {
					_, total := oldStatePage(all, state, stateDay, 1, per)
					pages := 2 // per 0 is 500 a page: the one page, then past the end
					if per > 0 {
						pages = total/per + 2
					}
					for page := 1; page <= pages; page++ {
						want, wantTotal := oldStatePage(all, state, stateDay, page, per)
						asked := filter
						asked.Page, asked.PerPage = page, per
						got, gotTotal, err := repo.StatePage(ctx, asked, state, stateDay)
						require.NoError(t, err)
						require.Equal(t, wantTotal, gotTotal, "total of %s, %+v", state, asked)
						require.Equal(t, want, got, "page of %s, %+v", state, asked)
					}
				}
			}
		}
		return nil
	}))

	// Read past RLS (the superuser), the query still counts only the
	// shop's own rows: it joins by tenant as well.
	require.NoError(t, tenant.WithTenant(f.ctx, f.app, func(ctx context.Context) error {
		appIDs, appTotal, err := repo.StatePage(ctx, invoices.Filter{}, invoices.StateOpen, stateDay)
		require.NoError(t, err)
		return tenant.WithTenant(f.ctx, f.gdb, func(ctx context.Context) error {
			ids, total, err := repositories.NewInvoiceRepo(f.gdb).StatePage(ctx, invoices.Filter{}, invoices.StateOpen, stateDay)
			require.NoError(t, err)
			assert.Equal(t, appTotal, total)
			assert.Equal(t, appIDs, ids)
			return nil
		})
	}))
}

func TestInvoiceRepo_ListByIDsKeepsTheOrderOfTheIDs(t *testing.T) {
	t.Parallel()
	f := newStateFixture(t, 30)
	repo := repositories.NewInvoiceRepo(f.app)
	require.NoError(t, tenant.WithTenant(f.ctx, f.app, func(ctx context.Context) error {
		all, err := repo.List(ctx, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true, Unlimited: true})
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(all), 3)
		ids := []string{all[2].ID, all[0].ID, "00000000-0000-0000-0000-000000000000", all[1].ID}

		got, err := repo.ListByIDs(ctx, ids)
		require.NoError(t, err)
		require.Len(t, got, 3, "an id not found is left out")
		assert.Equal(t, []invoices.Invoice{all[2], all[0], all[1]}, got, "read in full, as List reads them")

		none, err := repo.ListByIDs(ctx, nil)
		require.NoError(t, err)
		assert.Empty(t, none)
		return nil
	}))
}

// Around midnight the shop's time zone decides what is overdue: the
// service passes the shop's day to the query, not the database's.
func TestInvoiceService_OverdueByTheShopsDayAroundMidnight(t *testing.T) {
	t.Parallel()
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tenantID, ctx := newTestTenant()
	settings := repositories.NewTenantSettingsRepo(gdb)
	zone := func(tz string) {
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			return settings.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tenantID, DefaultCurrency: "EUR", Language: "nl",
				DefaultTaxCountry: "NL", Timezone: tz})
		}))
	}
	var id string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date)
			VALUES (?, 'EUR', 'issued', 'M-1', DATE '2026-11-12', DATE '2026-11-26') RETURNING id`, tenantID).Scan(&id).Error)
		return tx(ctx).Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, quantity_milli, unit_price_minor)
			VALUES (?, ?, 0, 1000, 1250)`, tenantID, id).Error
	}))
	overdueAt := func(now time.Time) []string {
		t.Helper()
		svc := appinvoices.NewService(app, repositories.NewInvoiceRepo(app), repositories.NewCustomerRepo(app), nil,
			repositories.NewVATCodeRepo(app), repositories.NewTenantSettingsRepo(app), repositories.NewOutboxRepository(app)).
			WithClock(func() time.Time { return now })
		list, total, err := svc.List(ctx, invoices.Filter{PerPage: 50}, invoices.StateOverdue)
		require.NoError(t, err)
		require.Len(t, list, total)
		return numbers(list)
	}
	beforeMidnight := time.Date(2026, 11, 26, 22, 30, 0, 0, time.UTC) // 23:30 in Amsterdam
	afterMidnight := time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC)  // 00:30 on the 27th in Amsterdam
	nextUTCDay := time.Date(2026, 11, 27, 3, 0, 0, 0, time.UTC)       // 22:00 on the 26th in New York

	zone("Europe/Amsterdam")
	assert.Empty(t, overdueAt(beforeMidnight), "still the due date in Amsterdam")
	assert.Equal(t, []string{"M-1"}, overdueAt(afterMidnight), "the day after in Amsterdam, while still the due date in UTC")

	zone("")
	assert.Empty(t, overdueAt(afterMidnight), "a shop without a time zone keeps UTC's day")
	assert.Equal(t, []string{"M-1"}, overdueAt(nextUTCDay))

	zone("America/New_York")
	assert.Empty(t, overdueAt(nextUTCDay), "still the due date in New York")
}
