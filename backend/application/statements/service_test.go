package statements_test

import (
	"context"
	"encoding/xml"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 20; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
func ptr[T any](v T) *T                 { return &v }

type fakeJournal struct {
	tbTo      []time.Time
	balances  map[time.Time][]journal.Balance
	movements []journal.Balance
	mvFrom    []time.Time
	entries   []journal.Entry
	onCalls   int
	inCalls   int
	years     []journal.YearResult
	yearDates []time.Time
}

func (f *fakeJournal) ResultsByYear(_ context.Context, dates []time.Time) ([]journal.YearResult, error) {
	f.yearDates = dates
	return f.years, nil
}

func (f *fakeJournal) TrialBalance(_ context.Context, from, to, ys *time.Time) ([]journal.Balance, error) {
	if from != nil || ys != nil {
		panic("the reports read every line up to a date")
	}
	f.tbTo = append(f.tbTo, *to)
	return f.balances[*to], nil
}

func (f *fakeJournal) Movements(_ context.Context, from, _ time.Time) ([]journal.Balance, error) {
	f.mvFrom = append(f.mvFrom, from)
	return f.movements, nil
}

func (f *fakeJournal) BalancesOn(_ context.Context, dates []time.Time) ([][]journal.Balance, error) {
	f.onCalls++
	out := make([][]journal.Balance, len(dates))
	for i, d := range dates {
		f.tbTo = append(f.tbTo, d)
		out[i] = f.balances[d]
	}
	return out, nil
}

func (f *fakeJournal) MovementsIn(_ context.Context, spans []journal.Span) ([][]journal.Balance, error) {
	f.inCalls++
	out := make([][]journal.Balance, len(spans))
	for i, sp := range spans {
		f.mvFrom = append(f.mvFrom, sp.From)
		out[i] = f.movements
	}
	return out, nil
}

func (f *fakeJournal) Between(context.Context, time.Time, time.Time) ([]journal.Entry, error) {
	return f.entries, nil
}

type accounts []ledger.Account

func (a accounts) List(context.Context) ([]ledger.Account, error) { return a, nil }

type setup struct{ scheme string }

func (s setup) Get(context.Context) (*ledger.Setup, error) {
	return &ledger.Setup{Scheme: s.scheme}, nil
}

type years []periods.Year

func (y years) Years(context.Context) ([]periods.Year, error) { return y, nil }

type invs []invoices.Invoice

func (l invs) List(context.Context, invoices.Filter) ([]invoices.Invoice, error) { return l, nil }

type docs []incoming.Document

func (l docs) List(context.Context, incoming.Filter) ([]incoming.Document, error) { return l, nil }

type codes []vat.Code

func (c codes) List(context.Context) ([]vat.Code, error) { return c, nil }

type profile struct{ p settingsDomain.CompanyProfile }

func (p profile) Get(context.Context) (*settingsDomain.CompanyProfile, error) { return &p.p, nil }
func (profile) Upsert(context.Context, *settingsDomain.CompanyProfile) error  { return nil }

type shop struct{}

func (shop) Get(context.Context) (*settingsDomain.TenantSettings, error) {
	return &settingsDomain.TenantSettings{DefaultCurrency: "EUR"}, nil
}
func (shop) Upsert(context.Context, *settingsDomain.TenantSettings) error { return nil }

var chart = accounts{
	{ID: "bank", Code: "1100", Name: "Bank", Type: ledger.LiquidAssets, Taxonomy: "BLimBanRba"},
	{ID: "cap", Code: "0500", Name: "Capital", Type: ledger.Equity},
	{ID: "res", Code: "0900", Name: "Result", Type: ledger.Equity, Role: ledger.RoleResult},
	{ID: "sales", Code: "8000", Name: "Sales", Type: ledger.Revenue},
}

type books struct {
	j   *fakeJournal
	out *eventrecordtest.Outbox
}

func newService(t *testing.T, d appstatements.Deps) (*appstatements.Service, books) {
	b := books{j: &fakeJournal{balances: map[time.Time][]journal.Balance{}}, out: &eventrecordtest.Outbox{}}
	d.DB, d.Journal, d.Outbox = mockDB(t), b.j, b.out
	if d.Chart == nil {
		d.Chart = chart
	}
	if d.Setup == nil {
		d.Setup = setup{"nl-rgs-3.8"}
	}
	if d.Settings == nil {
		d.Settings = shop{}
	}
	if d.Profile == nil {
		d.Profile = profile{}
	}
	if d.Invoices == nil {
		d.Invoices = invs{}
	}
	if d.Incoming == nil {
		d.Incoming = docs{}
	}
	if d.Codes == nil {
		d.Codes = codes{}
	}
	if d.Years == nil {
		d.Years = years{}
	}
	d.Now = func() time.Time { return time.Date(2027, 1, 15, 9, 0, 0, 0, time.UTC) }
	return appstatements.NewService(d), b
}

func TestBalanceSheet_readsEveryLineUpToEachDate(t *testing.T) {
	svc, b := newService(t, appstatements.Deps{})
	b.j.balances[day(6, 30)] = []journal.Balance{{AccountID: "bank", DebitMinor: 1500}, {AccountID: "cap", CreditMinor: 1000}, {AccountID: "sales", CreditMinor: 500}}
	b.j.balances[day(3, 31)] = []journal.Balance{{AccountID: "bank", DebitMinor: 1000}, {AccountID: "cap", CreditMinor: 1000}}

	bs, err := svc.BalanceSheet(shopCtx(), []time.Time{day(6, 30), day(3, 31)})
	require.NoError(t, err)
	assert.Equal(t, []time.Time{day(6, 30), day(3, 31)}, b.j.tbTo)
	assert.Equal(t, 1, b.j.onCalls, "every column in one read")
	assert.Equal(t, []time.Time{day(6, 30), day(3, 31)}, bs.Dates)
	assert.Equal(t, []int64{1500, 1000}, bs.TotalAssets)
	assert.Equal(t, []int64{500, 0}, bs.Result)
	assert.True(t, bs.Balanced())
	assert.Equal(t, "BLim", bs.Assets[0].Groups[0].Heading.Code, "grouped under the chart scheme's heading")
	assert.Equal(t, "Liquide middelen", bs.Assets[0].Groups[0].Heading.Name)
}

func TestBalanceSheet_splitsTheResultPerOpenYear(t *testing.T) {
	svc, b := newService(t, appstatements.Deps{})
	b.j.balances[day(6, 30)] = []journal.Balance{{AccountID: "bank", DebitMinor: 500}, {AccountID: "sales", CreditMinor: 500}}
	b.j.years = []journal.YearResult{{Start: day(1, 1), End: day(12, 31), Amounts: []int64{-500}}}

	bs, err := svc.BalanceSheet(shopCtx(), []time.Time{day(6, 30)})
	require.NoError(t, err)
	assert.Equal(t, []time.Time{day(6, 30)}, b.j.yearDates, "the years on the same dates")
	require.Len(t, bs.OpenYears, 1)
	assert.Equal(t, "2026", bs.OpenYears[0].Label)
	assert.Equal(t, bs.Result, bs.OpenYears[0].Amounts)
}

func TestBalanceSheet_withoutSchemeHasNoHeadings(t *testing.T) {
	svc, b := newService(t, appstatements.Deps{Setup: setup{""}})
	b.j.balances[day(6, 30)] = []journal.Balance{{AccountID: "bank", DebitMinor: 1}, {AccountID: "cap", CreditMinor: 1}}
	bs, err := svc.BalanceSheet(shopCtx(), []time.Time{day(6, 30)})
	require.NoError(t, err)
	assert.Empty(t, bs.Assets[0].Groups[0].Heading.Code)
}

func TestProfitAndLoss_readsMovementsAndChecksRanges(t *testing.T) {
	svc, b := newService(t, appstatements.Deps{})
	b.j.movements = []journal.Balance{{AccountID: "sales", CreditMinor: 700}}
	pl, err := svc.ProfitAndLoss(shopCtx(), []statements.Range{{From: day(1, 1), To: day(6, 30)}, {From: day(1, 1), To: day(3, 31)}})
	require.NoError(t, err)
	assert.Equal(t, []time.Time{day(1, 1), day(1, 1)}, b.j.mvFrom)
	assert.Equal(t, 1, b.j.inCalls, "every column in one read")
	assert.Equal(t, []int64{700, 700}, pl.Result)

	_, err = svc.ProfitAndLoss(shopCtx(), []statements.Range{{From: day(2, 1), To: day(1, 1)}})
	assert.ErrorIs(t, err, appstatements.ErrRangeInvalid)
}

func TestStatements_checkTheirColumns(t *testing.T) {
	svc, _ := newService(t, appstatements.Deps{})
	_, err := svc.BalanceSheet(shopCtx(), nil)
	assert.ErrorIs(t, err, statements.ErrNoColumns)
	many := make([]time.Time, statements.MaxColumns+1)
	_, err = svc.BalanceSheet(shopCtx(), many)
	assert.ErrorIs(t, err, statements.ErrTooManyColumns)
	_, err = svc.ProfitAndLoss(shopCtx(), make([]statements.Range, statements.MaxColumns+1))
	assert.ErrorIs(t, err, statements.ErrTooManyColumns)
}

func TestAgeing_debtorsOpenOnTheDate(t *testing.T) {
	line := invoices.Line{QuantityMilli: 1000, UnitPriceMinor: 10000}
	inv := func(id string, issued time.Time, cur string, pays ...invoices.Payment) invoices.Invoice {
		return invoices.Invoice{ID: id, Number: id, Status: invoices.Issued, CustomerID: ptr("c1"), BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			Currency: cur, IssueDate: &issued, Lines: []invoices.Line{line}, Payments: pays}
	}
	paid := inv("paid-later", day(5, 1), "EUR", invoices.Payment{PaidOn: day(7, 1), AmountMinor: 10000})
	part := inv("part", day(4, 1), "EUR", invoices.Payment{PaidOn: day(4, 10), AmountMinor: 4000})
	credited := inv("credited", day(6, 1), "EUR")
	credited.CreditNotes = []invoices.CreditNoteRef{{IssueDate: day(6, 2), GrossMinor: -10000}}
	note := inv("note", day(6, 2), "EUR")
	note.CreditsInvoiceID = ptr("credited")
	svc, _ := newService(t, appstatements.Deps{Invoices: invs{paid, part, credited, note, inv("usd", day(6, 1), "USD"), inv("future", day(7, 1), "EUR")}})

	a, err := svc.Ageing(shopCtx(), appstatements.Debtors, day(6, 30))
	require.NoError(t, err)
	require.Len(t, a.Parties, 1)
	items := a.Parties[0].Items
	require.Len(t, items, 2)
	assert.Equal(t, "part", items[0].Number)
	assert.Equal(t, int64(6000), items[0].Open)
	assert.Equal(t, 2, items[0].Bucket, "90 days old")
	assert.Equal(t, "paid-later", items[1].Number, "paid only after the date")
	assert.Equal(t, int64(16000), a.Total)

	_, err = svc.Ageing(shopCtx(), "others", day(6, 30))
	assert.ErrorIs(t, err, appstatements.ErrUnknownSide)
}

func TestAgeing_creditorsOpenOnTheDate(t *testing.T) {
	doc := incoming.Document{ID: "d1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, SupplierID: ptr("s1"), SupplierName: "Beispiel GmbH",
		Reference: "F-1", DocumentDate: ptr(day(6, 1)), Currency: "EUR",
		Lines:    []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 5000}},
		Payments: []incoming.Payment{{PaidOn: day(6, 5), AmountMinor: 1000}}}
	general := incoming.Document{ID: "g", Kind: incoming.General, Status: incoming.Booked, DocumentDate: ptr(day(6, 1)), Currency: "EUR"}
	svc, _ := newService(t, appstatements.Deps{Incoming: docs{doc, general}})

	a, err := svc.Ageing(shopCtx(), appstatements.Creditors, day(6, 30))
	require.NoError(t, err)
	require.Len(t, a.Parties, 1)
	assert.Equal(t, "Beispiel GmbH", a.Parties[0].Name)
	assert.Equal(t, int64(4000), a.Total)
	assert.Equal(t, "incoming_document", a.Parties[0].Items[0].DocumentType)
}

// A supplier's credit note is money the supplier owes the shop: it takes
// the creditors down.
func TestAgeing_creditNoteLowersTheCreditors(t *testing.T) {
	bill := incoming.Document{ID: "d1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, SupplierID: ptr("s1"), SupplierName: "Beispiel GmbH",
		Reference: "F-1", DocumentDate: ptr(day(6, 1)), Currency: "EUR", Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 5000}}}
	credit := bill
	credit.ID, credit.Kind, credit.Reference = "d2", incoming.CreditNote, "NC-1"
	credit.Lines = []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 1500}}
	svc, _ := newService(t, appstatements.Deps{Incoming: docs{bill, credit}})

	a, err := svc.Ageing(shopCtx(), appstatements.Creditors, day(6, 30))
	require.NoError(t, err)
	assert.Equal(t, int64(3500), a.Total)
}

func TestAuditFile_writesTheYearAndRecordsTheDownload(t *testing.T) {
	y := periods.Year{ID: "y26", Start: day(1, 1), End: day(12, 31)}
	issued := day(3, 1)
	svc, b := newService(t, appstatements.Deps{
		Years: years{y},
		Profile: profile{settingsDomain.CompanyProfile{LegalName: "Example Shop B.V.", ChamberOfCommerce: "12345678", VATNumber: "NL123456782B01",
			Address: settingsDomain.CompanyAddress{Street: "Voorbeeldstraat", HouseNumber: "1", PostalCode: "1234 AB", City: "Amsterdam", Country: "NL"}}},
		Invoices: invs{{ID: "i1", Status: invoices.Issued, CustomerID: ptr("c1"), IssueDate: &issued, BillTo: invoices.BillTo{Name: "Jan Voorbeeld", Country: "NL"}}},
	})
	before := day(1, 1).AddDate(0, 0, -1)
	// Last year: capital in, a profit not closed.
	b.j.balances[before] = []journal.Balance{{AccountID: "bank", DebitMinor: 1500}, {AccountID: "cap", CreditMinor: 1000}, {AccountID: "sales", CreditMinor: 500}}
	b.j.entries = []journal.Entry{{ID: "e1", Kind: journal.KindAuto, Date: day(3, 1), Source: &journal.Source{Type: "sales_invoice", ID: "i1", Version: 1},
		Lines: []journal.Line{{AccountID: "bank", AmountMinor: 100, CustomerID: ptr("c1")}, {AccountID: "sales", AmountMinor: -100}}}}

	data, year, err := svc.AuditFile(shopCtx(), "y26", "nl")
	require.NoError(t, err)
	assert.Equal(t, y, year)

	var f struct {
		Company struct {
			Ident string `xml:"companyIdent"`
			Name  string `xml:"companyName"`
			Party []struct {
				Name string `xml:"custSupName"`
			} `xml:"customersSuppliers>customerSupplier"`
			Opening []struct {
				AccID string `xml:"accID"`
				Amnt  string `xml:"amnt"`
				Tp    string `xml:"amntTp"`
			} `xml:"openingBalance>obLine"`
			Journal string `xml:"transactions>journal>desc"`
		} `xml:"company"`
	}
	require.NoError(t, xml.Unmarshal(data, &f))
	assert.Equal(t, "12345678", f.Company.Ident)
	assert.Equal(t, "Example Shop B.V.", f.Company.Name)
	require.Len(t, f.Company.Party, 1)
	assert.Equal(t, "Jan Voorbeeld", f.Company.Party[0].Name)
	require.Len(t, f.Company.Opening, 3, "last year's unclosed result opens on the result account")
	assert.Equal(t, "0900", f.Company.Opening[2].AccID)
	assert.Equal(t, "5.00", f.Company.Opening[2].Amnt)
	assert.Equal(t, "C", f.Company.Opening[2].Tp)
	assert.Equal(t, "Verkoop", f.Company.Journal)

	ev, err := b.out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.auditfile.exported", ev.Subject)
	data2 := ev.Payload["data"].(map[string]any)
	assert.Equal(t, "2026-01-01", data2["start_date"])
	assert.EqualValues(t, 1, data2["entries"])

	_, _, err = svc.AuditFile(shopCtx(), "nope", "nl")
	assert.ErrorIs(t, err, appstatements.ErrYearNotFound)
}
