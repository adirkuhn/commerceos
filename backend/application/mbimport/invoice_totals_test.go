package mbimport_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// The check of invoices imported before #301 (made-up records).

// fakeSales are the shop's invoices, corrected as application/invoices
// does (invoices.Invoice.ChargedAs).
type fakeSales struct {
	byID    map[string]appmb.ImportedSale
	typed   []string
	readErr error
	fixErr  error
}

func (f *fakeSales) ImportedSales(_ context.Context, ids []string) ([]appmb.ImportedSale, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	var out []appmb.ImportedSale
	for _, id := range ids {
		if s, ok := f.byID[id]; ok && s.Invoice.External && s.Invoice.Status == invoices.Issued {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeSales) CorrectImportedSale(_ context.Context, id string, charges []invoices.LineCharge, typed bool) (*appmb.ImportedCorrection, error) {
	if f.fixErr != nil {
		return nil, f.fixErr
	}
	s := f.byID[id]
	if s.Filed {
		return nil, invoices.ErrImportPeriodFiled
	}
	next, err := s.Invoice.ChargedAs(charges)
	if err != nil {
		return nil, err
	}
	out := appmb.ImportedCorrection{Invoice: s.Invoice, Before: s.Invoice.Totals(), After: next.Totals()}
	if !invoices.TotalsDiffer(out.Before, out.After) {
		return &out, nil
	}
	s.Invoice, out.Invoice, out.Changed = next, next, true
	f.byID[id] = s
	if typed {
		f.typed = append(f.typed, id)
	}
	return &out, nil
}

// coffee is an invoice imported before the fix: 4 x 1.36 incl. 9%, 5.44,
// paid paid.
func coffee(id string, paid int64) invoices.Invoice {
	issued := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	due := issued.AddDate(0, 0, 14)
	inv := invoices.Invoice{ID: id, Number: "MB-" + id, Status: invoices.Issued, External: true, PricesIncludeTax: true, Currency: "EUR",
		IssueDate: &issued, DueDate: &due,
		Lines: []invoices.Line{{ID: id + "-l1", Description: "Coffee", QuantityMilli: 4000, UnitPriceMinor: 136, VATCodeID: ptr("low"), VATRateBasisPoints: 900}}}
	if paid != 0 {
		inv.Payments = []invoices.Payment{{ID: id + "-p", AmountMinor: paid, PaidOn: issued.AddDate(0, 0, 9)}}
	}
	return inv
}

func ptr(s string) *string { return &s }

// coffeeRecord is Moneybird's record of it: 4 x 1.3625 incl. 9% = 5.45,
// net 5.00, VAT 0.45 (total gives its total).
func coffeeRecord(id, total string) string {
	return `{"id": ` + id + `, "invoice_id": "MB", "state": "paid", "prices_are_incl_tax": true, "total_price_incl_tax": "` + total + `",
		"details": [{"tax_rate_id": 9, "amount_decimal": "4.0", "price": "1.3625", "total_price_excl_tax_with_discount": "5.0"}],
		"tax_totals": [{"tax_rate_id": 9, "taxable_amount": "5.0", "tax_amount": "0.45"}]}`
}

type totalsFixture struct {
	*fixture
	sales *fakeSales
}

// totalsSetUp has, imported from administration 100:
//
//	a: 5.44 here, 5.45 in Moneybird, paid 5.45   -> correct
//	b: 5.45 here already                          -> not listed
//	c: as a, booked in a filed period             -> filed
//	d: as a, a sale invoiced elsewhere            -> correct
//	e: as a, gone from Moneybird                  -> not found
//	f: Moneybird's lines don't come to its 6.00   -> check by hand
//	g: made here (not external), linked           -> never read
func totalsSetUp(t *testing.T) *totalsFixture {
	f := setUp(t)
	f.store.jobs = []*mbimport.Job{{ID: "job-1", AdministrationID: "100", State: mbimport.Done}}
	f.store.token = &mbimport.SavedToken{Sealed: []byte("sealed:good")}
	link := func(kind, source, target string) { f.store.links["100/"+kind+"/"+source] = target }
	link("sales_invoice", "10", "a")
	link("sales_invoice", "11", "b")
	link("sales_invoice", "12", "c")
	link("external_sales_invoice", "20", "d")
	link("sales_invoice", "13", "e")
	link("sales_invoice", "14", "f")
	link("sales_invoice", "15", "g")
	link("original", "10", "a")
	f.reader.records = map[string][]string{
		"sales_invoices":          {coffeeRecord("10", "5.45"), coffeeRecord("11", "5.45"), coffeeRecord("12", "5.45"), coffeeRecord("14", "6.0"), coffeeRecord("15", "5.45")},
		"external_sales_invoices": {coffeeRecord("20", "5.45")},
	}
	b, err := coffee("b", 545).ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}})
	require.NoError(t, err)
	own := coffee("g", 545)
	own.External = false
	sales := &fakeSales{byID: map[string]appmb.ImportedSale{
		"a": {Invoice: coffee("a", 545)}, "b": {Invoice: b}, "c": {Invoice: coffee("c", 545), Filed: true},
		"d": {Invoice: coffee("d", 545)}, "e": {Invoice: coffee("e", 545)}, "f": {Invoice: coffee("f", 0)}, "g": {Invoice: own},
	}}
	tf := &totalsFixture{fixture: f, sales: sales}
	tf.svc = appmb.NewService(appmb.Deps{DB: anyTx(t), Store: f.store, Source: source{f.reader}, Sealer: sealer{},
		Targets: f.shop, Sales: sales, Outbox: f.outbox, Now: func() time.Time { return *f.now }})
	return tf
}

func byInvoice(cases []appmb.TotalCase) map[string]appmb.TotalCase {
	out := map[string]appmb.TotalCase{}
	for _, c := range cases {
		out[c.InvoiceID] = c
	}
	return out
}

func TestCheckInvoiceTotals_ListsOnlyWhatDiffersAndChangesNothing(t *testing.T) {
	f := totalsSetUp(t)

	got, err := f.svc.CheckInvoiceTotals(ownerCtx(), "", 0)
	require.NoError(t, err)

	assert.True(t, got.Connected)
	assert.Equal(t, 7, got.Checked)
	assert.Equal(t, 7, got.Total)
	assert.Empty(t, got.NextCursor)
	cases := byInvoice(got.Cases)
	require.Len(t, cases, 5, "%+v", got.Cases)
	a := cases["a"]
	assert.Equal(t, mbimport.TotalCorrect, a.Status)
	assert.Equal(t, int64(544), a.Before.Gross)
	require.NotNil(t, a.Right)
	assert.Equal(t, int64(545), a.Right.Gross)
	assert.Equal(t, int64(500), a.Right.Net)
	assert.Equal(t, int64(45), a.Right.VAT)
	assert.Equal(t, int64(1), a.Difference())
	assert.Equal(t, int64(545), a.Paid)
	assert.Equal(t, invoices.StateRefundDue, a.State, "a cent paid too much now")
	assert.Equal(t, invoices.StatePaid, a.StateAfter, "paid once corrected")
	assert.Equal(t, []int{900}, a.Rates)
	assert.Equal(t, mbimport.TotalFiled, cases["c"].Status)
	require.NotNil(t, cases["c"].Right, "the difference in turnover and VAT, for the shop to decide")
	assert.Equal(t, int64(500-cases["c"].Before.Net), cases["c"].Right.Net-cases["c"].Before.Net)
	assert.Equal(t, mbimport.TotalCorrect, cases["d"].Status, "a sale invoiced elsewhere too")
	assert.Equal(t, mbimport.TotalNotFound, cases["e"].Status)
	assert.Nil(t, cases["e"].Right)
	assert.Equal(t, mbimport.TotalCheckByHand, cases["f"].Status)
	assert.NotContains(t, cases, "b", "right already")
	assert.NotContains(t, cases, "g", "made here")
	assert.Equal(t, int64(544), f.sales.byID["a"].Invoice.Totals().Gross, "a check changes nothing")
	assert.Equal(t, 1, f.reader.calls["fetch:sales_invoices"], "one request for the page")
	assert.Equal(t, 1, f.reader.calls["fetch:external_sales_invoices"])
}

func TestCheckInvoiceTotals_APageAtATime(t *testing.T) {
	f := totalsSetUp(t)
	var all []appmb.TotalCase
	cursor, pages := "", 0
	for {
		got, err := f.svc.CheckInvoiceTotals(ownerCtx(), cursor, 2)
		require.NoError(t, err)
		pages++
		assert.LessOrEqual(t, got.Checked, 2)
		all = append(all, got.Cases...)
		if got.NextCursor == "" {
			break
		}
		cursor = got.NextCursor
	}
	assert.Equal(t, 4, pages, "7 invoices, 2 at a time")
	assert.Len(t, all, 5)
}

func TestCorrectInvoiceTotals_CorrectsWhatMoneybirdHasThenNothingMore(t *testing.T) {
	f := totalsSetUp(t)

	got, err := f.svc.CorrectInvoiceTotals(ownerCtx(), []string{"a", "b", "c", "d", "e", "f", "g", "unknown"})
	require.NoError(t, err)
	cases := byInvoice(got.Cases)
	assert.True(t, cases["a"].Applied)
	assert.Equal(t, invoices.StatePaid, cases["a"].StateAfter)
	assert.Zero(t, cases["a"].BalanceAfter)
	assert.True(t, cases["d"].Applied)
	for _, id := range []string{"c", "e", "f"} {
		assert.False(t, cases[id].Applied, id+": listed only")
	}
	assert.Equal(t, int64(545), f.sales.byID["a"].Invoice.Totals().Gross)
	assert.Equal(t, int64(544), f.sales.byID["c"].Invoice.Totals().Gross, "a filed period is never changed")
	assert.Equal(t, int64(544), f.sales.byID["e"].Invoice.Totals().Gross)

	again, err := f.svc.CheckInvoiceTotals(ownerCtx(), "", 0)
	require.NoError(t, err)
	left := byInvoice(again.Cases)
	assert.NotContains(t, left, "a")
	assert.NotContains(t, left, "d")
	assert.Len(t, left, 3)
	twice, err := f.svc.CorrectInvoiceTotals(ownerCtx(), []string{"a", "d"})
	require.NoError(t, err)
	assert.Empty(t, twice.Cases, "run twice: nothing more")
}

func TestCorrectInvoiceTotals_PartlyPaidStaysOpen(t *testing.T) {
	f := totalsSetUp(t)
	s := f.sales.byID["a"]
	s.Invoice.Payments[0].AmountMinor = 300
	f.sales.byID["a"] = s

	got, err := f.svc.CorrectInvoiceTotals(ownerCtx(), []string{"a"})
	require.NoError(t, err)
	require.Len(t, got.Cases, 1)
	assert.True(t, got.Cases[0].Applied)
	assert.Equal(t, int64(245), got.Cases[0].BalanceAfter, "open for the right amount")
	assert.Equal(t, invoices.StateOverdue, got.Cases[0].StateAfter, "still owed, past its due date")
}

func TestCorrectInvoiceTotals_ARefusalIsKeptAndOthersGoOn(t *testing.T) {
	f := totalsSetUp(t)
	f.sales.fixErr = invoices.ErrImportLinesChanged
	got, err := f.svc.CorrectInvoiceTotals(ownerCtx(), []string{"a", "d"})
	require.NoError(t, err)
	require.Len(t, got.Cases, 2)
	for _, c := range got.Cases {
		assert.False(t, c.Applied)
		assert.Equal(t, invoices.ErrImportLinesChanged.Error(), c.Error)
	}
	f.sales.fixErr = errors.New("database down")
	_, err = f.svc.CorrectInvoiceTotals(ownerCtx(), []string{"a"})
	assert.ErrorContains(t, err, "database down")
}

func TestCheckInvoiceTotals_NotConnected(t *testing.T) {
	for name, cut := range map[string]func(f *totalsFixture){
		"no token":       func(f *totalsFixture) { f.store.token = nil },
		"token rejected": func(f *totalsFixture) { f.reader.fetchErr = mbimport.ErrTokenRejected },
	} {
		t.Run(name, func(t *testing.T) {
			f := totalsSetUp(t)
			cut(f)
			got, err := f.svc.CheckInvoiceTotals(ownerCtx(), "", 0)
			require.NoError(t, err)
			assert.False(t, got.Connected)
			cases := byInvoice(got.Cases)
			assert.NotContains(t, cases, "b", "its lines carry the amounts charged")
			assert.Equal(t, mbimport.TotalNotConnected, cases["a"].Status)
			assert.Nil(t, cases["a"].Right, "the payment is no proof")
			assert.Equal(t, mbimport.TotalFiled, cases["c"].Status)

			done, err := f.svc.CorrectInvoiceTotals(ownerCtx(), []string{"a"})
			require.NoError(t, err)
			require.Len(t, done.Cases, 1)
			assert.False(t, done.Cases[0].Applied, "nothing corrected without the right amounts")
		})
	}
}

func TestCheckInvoiceTotals_MoneybirdDown(t *testing.T) {
	f := totalsSetUp(t)
	f.reader.fetchErr = errors.New("moneybird unavailable")
	_, err := f.svc.CheckInvoiceTotals(ownerCtx(), "", 0)
	assert.ErrorContains(t, err, "moneybird unavailable")
	f.reader.fetchErr = nil
	f.sales.readErr = errors.New("database down")
	_, err = f.svc.CheckInvoiceTotals(ownerCtx(), "", 0)
	assert.ErrorContains(t, err, "database down")
}

func TestCheckInvoiceTotals_NeverImported(t *testing.T) {
	f := totalsSetUp(t)
	f.store.jobs = nil
	got, err := f.svc.CheckInvoiceTotals(ownerCtx(), "", 0)
	require.NoError(t, err)
	assert.Zero(t, got.Total)
	assert.Empty(t, got.Cases)
}

func TestTypeInvoiceTotal(t *testing.T) {
	f := totalsSetUp(t)

	got, err := f.svc.TypeInvoiceTotal(ownerCtx(), "e", 545, nil)
	require.NoError(t, err)
	assert.True(t, got.Applied)
	require.NotNil(t, got.Right)
	assert.Equal(t, int64(545), got.Right.Gross)
	assert.Equal(t, int64(45), got.Right.VAT)
	assert.Equal(t, []string{"e"}, f.sales.typed)
	assert.Equal(t, invoices.StatePaid, got.StateAfter)

	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "a", 545, nil)
	assert.ErrorIs(t, err, appmb.ErrTypedNotNeeded, "Moneybird's own amounts are taken")
	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "c", 545, nil)
	assert.ErrorIs(t, err, invoices.ErrImportPeriodFiled)
	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "g", 545, nil)
	assert.ErrorIs(t, err, appmb.ErrInvoiceNotImported, "made here")
	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "nope", 545, nil)
	assert.ErrorIs(t, err, appmb.ErrInvoiceNotImported)
	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "f", 900, nil)
	assert.ErrorIs(t, err, mbimport.ErrTypedNotRounding)
	f.sales.fixErr = invoices.ErrImportPeriodFiled
	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "f", 545, nil)
	assert.ErrorIs(t, err, invoices.ErrImportPeriodFiled, "a refusal keeps its code")
	f.sales.fixErr = nil

	two := f.sales.byID["f"]
	two.Invoice.Lines = append(two.Invoice.Lines, invoices.Line{ID: "f-l2", Description: "Mug", QuantityMilli: 1000, UnitPriceMinor: 1210,
		VATCodeID: ptr("high"), VATRateBasisPoints: 2100})
	f.sales.byID["f"] = two
	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "f", 1755, nil)
	assert.ErrorIs(t, err, mbimport.ErrTypedPerRate)
	got, err = f.svc.TypeInvoiceTotal(ownerCtx(), "f", 1755, map[int]int64{900: 545, 2100: 1210})
	require.NoError(t, err)
	assert.Equal(t, int64(1755), got.Right.Gross)
	assert.Equal(t, int64(255), got.Right.VAT)
}

func TestInvoiceTotals_Off(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.CheckInvoiceTotals(ownerCtx(), "", 0)
	assert.ErrorIs(t, err, appmb.ErrTotalsCheckOff)
	_, err = f.svc.CorrectInvoiceTotals(ownerCtx(), nil)
	assert.ErrorIs(t, err, appmb.ErrTotalsCheckOff)
	_, err = f.svc.TypeInvoiceTotal(ownerCtx(), "a", 1, nil)
	assert.ErrorIs(t, err, appmb.ErrTotalsCheckOff)
}
