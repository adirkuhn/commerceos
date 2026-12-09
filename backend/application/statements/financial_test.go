package statements_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

type fakeReports struct {
	moves     []statements.VATMovement
	asked     []string
	customers map[string]string
	suppliers map[string]string
}

func (f *fakeReports) VATMovements(context.Context, time.Time, time.Time) ([]statements.VATMovement, error) {
	return f.moves, nil
}

func (f *fakeReports) CustomerNames(_ context.Context, ids []string) (map[string]string, error) {
	f.asked = append(f.asked, ids...)
	return f.customers, nil
}

func (f *fakeReports) SupplierNames(_ context.Context, ids []string) (map[string]string, error) {
	f.asked = append(f.asked, ids...)
	return f.suppliers, nil
}

var finChart = accounts{
	{ID: "bank", Code: "1100", Name: "Bank", Type: ledger.LiquidAssets},
	{ID: "deb", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors},
	{ID: "cred", Code: "1600", Name: "Creditors", Type: ledger.CurrentLiabilities, Role: ledger.RoleCreditors},
	{ID: "sales", Code: "8000", Name: "Sales", Type: ledger.Revenue},
	{ID: "rent", Code: "4100", Name: "Rent", Type: ledger.Expenses},
}

func TestCashFlow_opensTheDayBefore(t *testing.T) {
	svc, b := newService(t, appstatements.Deps{Chart: finChart})
	b.j.balances[day(1, 31)] = []journal.Balance{{AccountID: "bank", DebitMinor: 1000}}
	b.j.entries = []journal.Entry{{Date: day(2, 3), Lines: []journal.Line{{AccountID: "bank", AmountMinor: 500}, {AccountID: "deb", AmountMinor: -500}}}}

	cf, err := svc.CashFlow(shopCtx(), statements.Range{From: day(2, 1), To: day(2, 28)})

	require.NoError(t, err)
	assert.Equal(t, []time.Time{day(1, 31)}, b.j.tbTo)
	require.Len(t, cf.Accounts, 1)
	assert.Equal(t, int64(1000), cf.Accounts[0].Opening)
	assert.Equal(t, int64(1500), cf.Accounts[0].Closing)
}

func TestCashFlow_rangeChecked(t *testing.T) {
	svc, _ := newService(t, appstatements.Deps{Chart: finChart})
	_, err := svc.CashFlow(shopCtx(), statements.Range{From: day(3, 1), To: day(2, 1)})
	assert.ErrorIs(t, err, appstatements.ErrRangeInvalid)
}

func TestTrend_readsEachBucketAndTheYearBefore(t *testing.T) {
	svc, b := newService(t, appstatements.Deps{Chart: finChart})
	b.j.movements = []journal.Balance{{AccountID: "sales", CreditMinor: 100}}

	tr, err := svc.Trend(shopCtx(), statements.Range{From: day(1, 1), To: day(6, 30)}, statements.Quarter, true)

	require.NoError(t, err)
	assert.Len(t, tr.Buckets, 2)
	assert.Len(t, tr.Compare, 2)
	assert.Equal(t, []time.Time{day(1, 1), day(4, 1), day(1, 1).AddDate(-1, 0, 0), day(4, 1).AddDate(-1, 0, 0)}, b.j.mvFrom)
	assert.Equal(t, []int64{100, 100, 100, 100}, tr.Result)
}

func TestTrend_withoutCompare(t *testing.T) {
	svc, b := newService(t, appstatements.Deps{Chart: finChart})
	tr, err := svc.Trend(shopCtx(), statements.Range{From: day(1, 1), To: day(3, 31)}, statements.Month, false)
	require.NoError(t, err)
	assert.Len(t, tr.Buckets, 3)
	assert.Empty(t, tr.Compare)
	assert.Len(t, b.j.mvFrom, 3)
}

func TestTrend_errors(t *testing.T) {
	svc, _ := newService(t, appstatements.Deps{Chart: finChart})
	_, err := svc.Trend(shopCtx(), statements.Range{From: day(1, 1), To: day(3, 31)}, "week", false)
	assert.ErrorIs(t, err, statements.ErrUnknownGrain)
}

func TestParties_namesCustomers(t *testing.T) {
	rep := &fakeReports{customers: map[string]string{"c1": "Jan Voorbeeld"}}
	svc, b := newService(t, appstatements.Deps{Chart: finChart, Reports: rep})
	c1 := "c1"
	b.j.entries = []journal.Entry{{ID: "e1", Date: day(1, 5), Source: &journal.Source{Type: "invoice", ID: "inv1", Version: 1},
		Lines: []journal.Line{{AccountID: "deb", AmountMinor: 1000, CustomerID: &c1}, {AccountID: "sales", AmountMinor: -1000}}}}

	got, err := svc.Parties(shopCtx(), statements.CustomerRevenue, statements.Range{From: day(1, 1), To: day(12, 31)})

	require.NoError(t, err)
	require.Len(t, got.Parties, 1)
	assert.Equal(t, "Jan Voorbeeld", got.Parties[0].Name)
	assert.Equal(t, int64(1000), got.Parties[0].Amount)
	assert.Equal(t, []string{"c1"}, rep.asked)
}

func TestParties_suppliersAndErrors(t *testing.T) {
	rep := &fakeReports{suppliers: map[string]string{"s1": "Beispiel GmbH"}}
	svc, b := newService(t, appstatements.Deps{Chart: finChart, Reports: rep})
	s1 := "s1"
	b.j.entries = []journal.Entry{{ID: "e1", Date: day(1, 5), Lines: []journal.Line{
		{AccountID: "rent", AmountMinor: 700}, {AccountID: "cred", AmountMinor: -700, SupplierID: &s1}}}}

	got, err := svc.Parties(shopCtx(), statements.SupplierCosts, statements.Range{From: day(1, 1), To: day(12, 31)})
	require.NoError(t, err)
	require.Len(t, got.Parties, 1)
	assert.Equal(t, "Beispiel GmbH", got.Parties[0].Name)

	_, err = svc.Parties(shopCtx(), "employees", statements.Range{From: day(1, 1), To: day(12, 31)})
	assert.ErrorIs(t, err, appstatements.ErrUnknownPartySide)
	_, err = svc.Parties(shopCtx(), statements.SupplierCosts, statements.Range{From: day(2, 1), To: day(1, 1)})
	assert.ErrorIs(t, err, appstatements.ErrRangeInvalid)
}

func TestVATByCode(t *testing.T) {
	rep := &fakeReports{moves: []statements.VATMovement{
		{CodeID: "high", Side: vatreturn.Base, AmountMinor: -1000}, {CodeID: "high", Side: vatreturn.Payable, AmountMinor: -210}}}
	svc, _ := newService(t, appstatements.Deps{Chart: finChart, Reports: rep,
		Codes: codes{{ID: "high", Name: "21%", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}}}})

	got, err := svc.VATByCode(shopCtx(), statements.Range{From: day(1, 1), To: day(3, 31)})

	require.NoError(t, err)
	require.Len(t, got.Rows, 1)
	assert.Equal(t, int64(1000), got.Rows[0].Base)
	assert.Equal(t, int64(210), got.Owed)
}
