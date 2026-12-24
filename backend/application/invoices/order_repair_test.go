package invoices_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// The repair of invoices made from an order before issue #116 whose total
// is not the order's.

// newMockGormDBTimes answers n tenant transactions.
func newMockGormDBTimes(t *testing.T, n int) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// repairStore is the repair's store over the in-memory invoices: the
// issued invoices made from the stub's one order.
type repairStore struct {
	d        deps
	booked   map[string]time.Time
	unlinked []string
	// refunds are the order's, when it has any (#295).
	refunds *memRefunds
}

func (r *repairStore) OrderInvoices(_ context.Context, after string, limit int) ([]invoices.OrderInvoice, error) {
	var out []invoices.OrderInvoice
	for _, inv := range r.d.repo.byID {
		if inv.Status != invoices.Issued || inv.External || inv.IsCreditNote() || inv.SalesOrderID == nil || inv.ID <= after {
			continue
		}
		o := r.d.orders.order
		oi := invoices.OrderInvoice{Invoice: r.d.repo.read(inv), OrderNumber: o.Number, OrderCurrency: o.CurrencyCode, OrderTotalMinor: o.TotalMinorUnits,
			OrderLines: r.d.orders.lines}
		if r.refunds != nil {
			all, _ := r.refunds.ListBySalesOrder(context.Background(), o.ID)
			oi.RefundsAfterIssue = all.AfterInvoiceIssued()
		}
		out = append(out, oi)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Invoice.ID < out[b].Invoice.ID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *repairStore) UnlinkOrder(_ context.Context, id string) error {
	inv := r.d.repo.byID[id]
	inv.SalesOrderID = nil
	r.d.repo.byID[id] = inv
	r.unlinked = append(r.unlinked, id)
	return nil
}

func (r *repairStore) MovePayments(_ context.Context, from, to string) (int, error) {
	moved := r.d.repo.payments[from]
	for i := range moved {
		moved[i].InvoiceID = to
	}
	r.d.repo.payments[to] = append(r.d.repo.payments[to], moved...)
	delete(r.d.repo.payments, from)
	return len(moved), nil
}

func (r *repairStore) BookedOn(_ context.Context, sources []string) ([]time.Time, error) {
	var out []time.Time
	for _, s := range sources {
		if d, ok := r.booked[s]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

// legacyInvoice is the webshop order's invoice as CommerceOS made it
// before the fix: VAT once per rate, 77.25 for a 77.24 order, paid with
// the order's total.
func legacyInvoice(d deps) invoices.Invoice {
	issuedOn := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	due := issuedOn.AddDate(0, 0, 14)
	inv := invoices.Invoice{ID: "inv-a", TenantID: tenantID, Number: "2026-0042", Status: invoices.Issued, CustomerID: str("cust-1"),
		SalesOrderID: str("order-1"), BillTo: invoices.BillTo{Name: "Example Shop B.V."}, Reference: "1001", Currency: "EUR", Language: "en",
		IssueDate: &issuedOn, DueDate: &due, PaymentTermDays: 14}
	for _, li := range d.orders.lines {
		desc := li.Name
		if li.Quantity > 1 && li.TotalMinorUnits%li.Quantity != 0 {
			desc = itoa(li.Quantity) + " × " + li.Name
		}
		inv.Lines = append(inv.Lines, invoices.Line{ID: "line-" + li.Name, Description: desc, QuantityMilli: 1000, UnitPriceMinor: li.TotalMinorUnits,
			VATCodeID: str("sales_low"), VATRateBasisPoints: 900})
	}
	return inv
}

func itoa(n int64) string { return string(rune('0' + n)) }

type repairSetup struct {
	d     deps
	store *repairStore
	lock  periods.Lock
}

func newRepairSetup(t *testing.T) *repairSetup {
	t.Helper()
	d := webshopOrder()
	inv := legacyInvoice(d)
	require.Equal(t, int64(7725), inv.Totals().Gross, "the fixture is the issue's: a cent too much")
	d.repo.byID[inv.ID] = inv
	d.repo.payments[inv.ID] = []invoices.Payment{{ID: "pay-1", InvoiceID: inv.ID, PaidOn: *inv.IssueDate, AmountMinor: 7724}}
	return &repairSetup{d: d, store: &repairStore{d: d, booked: map[string]time.Time{}}}
}

func (r *repairSetup) service(t *testing.T) *appinvoices.Service {
	return appinvoices.NewService(newMockGormDBTimes(t, 10), r.d.repo, r.d.customers, r.d.orders, dutchCodes(), dutchShop(), r.d.outbox).
		WithClock(func() time.Time { return today }).
		WithOrderRepair(appinvoices.OrderRepair{Store: r.store, Bookings: r.store, Locks: fakeLocks(r.lock)})
}

func (r *repairSetup) balance(id string) int64 {
	inv, _ := r.d.repo.Get(context.Background(), id)
	return inv.Settlement(today).Balance
}

func TestOrderTotalRepair_DryRunReportsAndChangesNothing(t *testing.T) {
	r := newRepairSetup(t)
	before := r.d.repo.byID["inv-a"]

	got, err := r.service(t).OrderTotalRepair(shopCtx())

	require.NoError(t, err)
	assert.Equal(t, 1, got.Checked)
	require.Len(t, got.Cases, 1)
	c := got.Cases[0]
	assert.Equal(t, "2026-0042", c.InvoiceNumber)
	assert.Equal(t, "1001", c.OrderNumber)
	assert.Equal(t, int64(7724), c.OrderTotal)
	assert.Equal(t, int64(7725), c.InvoiceTotal)
	assert.Equal(t, int64(1), c.Difference())
	assert.Equal(t, int64(7724), c.Paid)
	assert.False(t, c.Sent)
	assert.False(t, c.Filed)
	assert.Equal(t, invoices.RepairInPlace, c.Action)
	assert.False(t, c.Applied)
	assert.Equal(t, before, r.d.repo.byID["inv-a"], "a dry run changes nothing")
	assert.Empty(t, r.d.outbox.Events)
}

func TestRepairOrderTotals_CorrectsAnUnsentInvoiceInPlace(t *testing.T) {
	r := newRepairSetup(t)

	got, err := r.service(t).RepairOrderTotals(shopCtx(), nil)

	require.NoError(t, err)
	require.Len(t, got.Cases, 1)
	c := got.Cases[0]
	assert.Empty(t, c.Error)
	assert.True(t, c.Applied)
	assert.Equal(t, int64(7724), c.TotalAfter)
	inv := r.d.repo.byID["inv-a"]
	assert.Equal(t, "2026-0042", inv.Number, "the same invoice")
	assert.Equal(t, int64(7724), inv.Totals().Gross)
	assert.Equal(t, int64(637), inv.Totals().VAT)
	e := inv.Lines[4]
	assert.Equal(t, "Product E", e.Description, "the quantity no longer in the wording")
	assert.Equal(t, int64(5000), e.QuantityMilli)
	assert.Equal(t, "line-Product E", e.ID)
	assert.Equal(t, int64(0), r.balance("inv-a"), "the order's payment pays it")
	last := r.d.outbox.Events[len(r.d.outbox.Events)-1]
	assert.Equal(t, "invoices.invoice.corrected", last.Subject)

	again, err := r.service(t).RepairOrderTotals(shopCtx(), nil)
	require.NoError(t, err)
	assert.Empty(t, again.Cases, "run again: nothing left")
}

func TestRepairOrderTotals_CreditsAndReissuesASentInvoice(t *testing.T) {
	r := newRepairSetup(t)
	inv := r.d.repo.byID["inv-a"]
	sent := today.AddDate(0, 0, -5)
	inv.SentAt = &sent
	r.d.repo.byID["inv-a"] = inv

	got, err := r.service(t).RepairOrderTotals(shopCtx(), nil)

	require.NoError(t, err)
	require.Len(t, got.Cases, 1)
	c := got.Cases[0]
	require.Empty(t, c.Error)
	assert.Equal(t, invoices.RepairReissue, c.Action)
	assert.NotEmpty(t, c.CreditNoteNumber)
	assert.NotEmpty(t, c.NewInvoiceNumber)
	old := r.d.repo.byID["inv-a"]
	assert.Equal(t, int64(7725), old.Totals().Gross, "a sent invoice is never changed")
	assert.Nil(t, old.SalesOrderID, "no longer the order's invoice")
	note := r.d.repo.byID[c.CreditNoteID]
	assert.Equal(t, invoices.Issued, note.Status)
	assert.Equal(t, int64(-7725), note.Totals().Gross, "credited in full")
	next := r.d.repo.byID[c.NewInvoiceID]
	assert.Equal(t, invoices.Issued, next.Status)
	assert.Equal(t, "order-1", *next.SalesOrderID)
	assert.Equal(t, int64(7724), next.Totals().Gross)
	assert.Equal(t, int64(5000), next.Lines[4].QuantityMilli)
	assert.Equal(t, "Product E", next.Lines[4].Description)
	assert.Equal(t, int64(0), r.balance("inv-a"), "the old one: credited, its payment gone")
	assert.Equal(t, int64(0), r.balance(c.NewInvoiceID), "the new one: paid by the moved payment")
	last := r.d.outbox.Events[len(r.d.outbox.Events)-1]
	assert.Equal(t, "invoices.invoice.reissued", last.Subject)

	again, err := r.service(t).RepairOrderTotals(shopCtx(), nil)
	require.NoError(t, err)
	assert.Empty(t, again.Cases, "run again: nothing left")
}

func TestRepairOrderTotals_AnInvoiceInAFiledPeriodIsReissued(t *testing.T) {
	r := newRepairSetup(t)
	filedTo := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	r.lock = periods.Lock{VATTo: &filedTo}

	got, err := r.service(t).OrderTotalRepair(shopCtx())

	require.NoError(t, err)
	require.Len(t, got.Cases, 1)
	assert.True(t, got.Cases[0].Filed)
	assert.Equal(t, invoices.RepairNone, got.Cases[0].Action, "its payment is in the filed period too")
	assert.Equal(t, invoices.SkipPaymentLocked, got.Cases[0].Skip)

	r.d.repo.payments["inv-a"][0].PaidOn = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	got, err = r.service(t).OrderTotalRepair(shopCtx())
	require.NoError(t, err)
	assert.Equal(t, invoices.RepairReissue, got.Cases[0].Action)
}

func TestRepairOrderTotals_LeavesAnInvoiceEditedByHand(t *testing.T) {
	r := newRepairSetup(t)
	inv := r.d.repo.byID["inv-a"]
	inv.Lines = append(inv.Lines, invoices.Line{Description: "Gift wrap", QuantityMilli: 1000, UnitPriceMinor: 63, VATCodeID: str("sales_low"), VATRateBasisPoints: 900})
	r.d.repo.byID["inv-a"] = inv

	got, err := r.service(t).RepairOrderTotals(shopCtx(), nil)

	require.NoError(t, err)
	require.Len(t, got.Cases, 1)
	assert.Equal(t, invoices.SkipEditedByHand, got.Cases[0].Skip)
	assert.False(t, got.Cases[0].Applied)
	assert.Equal(t, inv, r.d.repo.byID["inv-a"])
}

func TestRepairOrderTotals_OnlyTheInvoicesNamed(t *testing.T) {
	r := newRepairSetup(t)

	got, err := r.service(t).RepairOrderTotals(shopCtx(), []string{"another"})

	require.NoError(t, err)
	assert.Empty(t, got.Cases)
	assert.Equal(t, int64(7725), r.d.repo.byID["inv-a"].Totals().Gross)
}

// An old invoice whose EUR 0.05 line at 9% was booked under sales_zero
// (its VAT rounds to EUR 0.00, so the rate looked like 0%): the total is
// the order's, the VAT code is not. The dry run lists it, applying it
// puts the line under the order line's code, and a run again finds
// nothing (#177).
func TestRepairOrderTotals_AWrongVATCodeWithTheRightTotal(t *testing.T) {
	d := newDeps()
	d.orders = stubOrders{
		order: oms.SalesOrder{ID: "order-1", Number: "1002", CustomerID: str("cust-1"), CurrencyCode: "EUR", TotalMinorUnits: 5},
		lines: []oms.SalesOrderLineItem{{Name: "Sample", Quantity: 1, PriceMinorUnits: 5, TotalMinorUnits: 5, TotalTaxMinorUnits: 0, VATCodeID: str("sales_low")}},
	}
	issuedOn := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	d.repo.byID["inv-a"] = invoices.Invoice{ID: "inv-a", TenantID: tenantID, Number: "2026-0043", Status: invoices.Issued, CustomerID: str("cust-1"),
		SalesOrderID: str("order-1"), BillTo: invoices.BillTo{Name: "Example Shop B.V."}, Currency: "EUR", Language: "en", IssueDate: &issuedOn,
		Lines: []invoices.Line{{ID: "line-1", Description: "Sample", QuantityMilli: 1000, UnitPriceMinor: 5, VATCodeID: str("sales_zero")}}}
	r := &repairSetup{d: d, store: &repairStore{d: d, booked: map[string]time.Time{}}}

	dry, err := r.service(t).OrderTotalRepair(shopCtx())
	require.NoError(t, err)
	require.Len(t, dry.Cases, 1, "listed although the total is right")
	c := dry.Cases[0]
	assert.Equal(t, invoices.ReasonVATCode, c.Reason)
	assert.Equal(t, int64(0), c.Difference())
	assert.Equal(t, invoices.RepairInPlace, c.Action)
	assert.Equal(t, "sales_zero", *r.d.repo.byID["inv-a"].Lines[0].VATCodeID, "a dry run changes nothing")

	got, err := r.service(t).RepairOrderTotals(shopCtx(), nil)
	require.NoError(t, err)
	require.Len(t, got.Cases, 1)
	require.Empty(t, got.Cases[0].Error)
	assert.True(t, got.Cases[0].Applied)
	inv := r.d.repo.byID["inv-a"]
	assert.Equal(t, "sales_low", *inv.Lines[0].VATCodeID, "the order line's code: the 9% box")
	assert.Equal(t, int64(5), inv.Totals().Gross)
	assert.Equal(t, int64(0), inv.Totals().VAT, "the VAT as charged")
	e := r.d.outbox.Events[len(r.d.outbox.Events)-1]
	assert.Equal(t, "invoices.invoice.corrected", e.Subject)
	assert.Equal(t, "vat_code", e.Data()["reason"])

	again, err := r.service(t).OrderTotalRepair(shopCtx())
	require.NoError(t, err)
	assert.Empty(t, again.Cases, "run again: nothing left")
}

func TestOrderTotalRepair_Off(t *testing.T) {
	_, err := newDeps().service(t).OrderTotalRepair(shopCtx())
	assert.ErrorIs(t, err, appinvoices.ErrRepairOff)
}
