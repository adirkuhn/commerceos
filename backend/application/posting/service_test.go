package posting_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

var (
	now = time.Date(2026, 5, 6, 9, 0, 0, 0, time.UTC)
	day = time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
)

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

func ptr(s string) *string { return &s }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 200; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// books is the journal: the poster and the entries store at once.
type books struct {
	entries []*journal.Entry
	lock    periods.Lock
}

func (b *books) Lock(context.Context) (periods.Lock, error) { return b.lock, nil }

func (b *books) Post(_ context.Context, d journal.Draft) (*journal.Entry, error) {
	e, err := journal.NewEntry(tenantID, d, now)
	if err != nil {
		return nil, err
	}
	e.ID = fmt.Sprintf("e%d", len(b.entries)+1)
	b.entries = append(b.entries, e)
	return e, nil
}

func (b *books) Reverse(_ context.Context, id string, date time.Time) (*journal.Entry, error) {
	for _, e := range b.entries {
		if e.ID == id {
			r, err := e.Reverse(date, now)
			if err != nil {
				return nil, err
			}
			r.ID = fmt.Sprintf("e%d", len(b.entries)+1)
			e.ReversedByID = r.ID
			b.entries = append(b.entries, r)
			return r, nil
		}
	}
	return nil, journal.ErrNotFound
}

func (b *books) LatestBySource(_ context.Context, t, id string) (*journal.Entry, error) {
	var out *journal.Entry
	for _, e := range b.entries {
		if e.Source != nil && e.Source.Type == t && e.Source.ID == id && (out == nil || e.Source.Version > out.Source.Version) {
			out = e
		}
	}
	return out, nil
}

func (b *books) auto() []*journal.Entry {
	var out []*journal.Entry
	for _, e := range b.entries {
		if e.Kind == journal.KindAuto {
			out = append(out, e)
		}
	}
	return out
}

type index struct {
	ids      map[posting.SourceType][]string
	owners   map[string]string
	problems map[string]*postingapp.Problem
	books    *books
	// checked are the documents synced, as type/id; touched are those
	// changed since.
	checked, touched map[string]bool
	// scans are the IDs calls, as "type changed".
	scans []string
	// before are the documents, as type/id, dated before the books start.
	before map[string]bool
}

func (x *index) Lock(context.Context, posting.SourceType, string) error { return nil }
func (x *index) IDs(_ context.Context, t posting.SourceType, changed bool) ([]string, error) {
	x.scans = append(x.scans, fmt.Sprintf("%s %v", t, changed))
	var out []string
	for _, id := range x.ids[t] {
		key := string(t) + "/" + id
		if changed && x.checked[key] && !x.touched[key] && x.problems[key] == nil {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}
func (x *index) BeforeBooks(_ context.Context, t posting.SourceType, id string) (bool, error) {
	return x.before[string(t)+"/"+id], nil
}
func (x *index) MarkChecked(_ context.Context, t posting.SourceType, id string) error {
	if x.checked == nil {
		x.checked = map[string]bool{}
	}
	x.checked[string(t)+"/"+id] = true
	delete(x.touched, string(t)+"/"+id)
	return nil
}
func (x *index) Posted(_ context.Context, t posting.SourceType) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, e := range x.books.entries {
		if e.Source != nil && e.Source.Type == string(t) && !seen[e.Source.ID] {
			seen[e.Source.ID] = true
			if latest, _ := x.books.LatestBySource(context.Background(), string(t), e.Source.ID); latest.ReversedByID == "" {
				out = append(out, e.Source.ID)
			}
		}
	}
	return out, nil
}
func (x *index) PaymentOwner(_ context.Context, _ posting.SourceType, id string) (string, error) {
	return x.owners[id], nil
}
func (x *index) RecordProblem(_ context.Context, t posting.SourceType, id, code string, at time.Time) (*postingapp.Problem, error) {
	k := string(t) + "/" + id
	p, ok := x.problems[k]
	if !ok {
		p = &postingapp.Problem{ID: "p-" + id, SourceType: t, SourceID: id, FirstSeenAt: at}
		x.problems[k] = p
	}
	p.Code, p.LastSeenAt = code, at
	p.Attempts++
	return p, nil
}
func (x *index) ClearProblem(_ context.Context, t posting.SourceType, id string) error {
	delete(x.problems, string(t)+"/"+id)
	return nil
}
func (x *index) ListProblems(context.Context) ([]postingapp.Problem, error) {
	var out []postingapp.Problem
	for _, p := range x.problems {
		out = append(out, *p)
	}
	return out, nil
}
func (x *index) GetProblem(_ context.Context, id string) (*postingapp.Problem, error) {
	for _, p := range x.problems {
		if p.ID == id {
			c := *p
			return &c, nil
		}
	}
	return nil, nil
}
func (x *index) Tenants(context.Context) ([]string, error) { return []string{tenantID}, nil }

type chart struct {
	accounts []ledger.Account
	setup    *ledger.Setup
}

func (c *chart) List(context.Context) ([]ledger.Account, error) {
	return append([]ledger.Account(nil), c.accounts...), nil
}
func (c *chart) Get(context.Context) (*ledger.Setup, error)   { return c.setup, nil }
func (c *chart) Save(_ context.Context, s ledger.Setup) error { c.setup = &s; return nil }

type shop struct{}

func (shop) Get(context.Context) (*settingsDomain.TenantSettings, error) {
	return &settingsDomain.TenantSettings{DefaultCurrency: "EUR", Language: "en"}, nil
}
func (shop) Upsert(context.Context, *settingsDomain.TenantSettings) error { return nil }

type docs struct {
	invoices  map[string]*invoices.Invoice
	documents map[string]*incoming.Document
	txs       map[string]*banking.Transaction
	accounts  map[string]*banking.Summary
	pays      map[string][]banking.LinkedPayment
	allocs    map[string][]banking.Allocation
}

func (d *docs) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	if inv, ok := d.invoices[id]; ok {
		c := *inv
		return &c, nil
	}
	return nil, invoices.ErrNotFound
}

type docReader struct{ d *docs }

func (r docReader) Get(_ context.Context, id string) (*incoming.Document, error) {
	if doc, ok := r.d.documents[id]; ok {
		c := *doc
		return &c, nil
	}
	return nil, incoming.ErrNotFound
}
func (d *docs) GetTransaction(_ context.Context, id string) (*banking.Transaction, error) {
	if t, ok := d.txs[id]; ok {
		return t, nil
	}
	return nil, banking.ErrTransactionNotFound
}
func (d *docs) GetAccount(_ context.Context, id string) (*banking.Summary, error) {
	return d.accounts[id], nil
}
func (d *docs) Allocations(_ context.Context, id string) ([]banking.Allocation, error) {
	return d.allocs[id], nil
}
func (d *docs) Payments(_ context.Context, id string) ([]banking.LinkedPayment, error) {
	return d.pays[id], nil
}

type fixture struct {
	svc    *postingapp.Service
	books  *books
	index  *index
	chart  *chart
	docs   *docs
	stock  *stockFake
	rates  *ratesFake
	vat    *vatCodesFake
	outbox *eventrecordtest.Outbox
}

type vatCodesFake struct{ codes []vat.Code }

func (v *vatCodesFake) List(context.Context) ([]vat.Code, error) { return v.codes, nil }

func setUp(t *testing.T) *fixture {
	t.Helper()
	accounts, err := ledger.Plan("", nil, "en")
	require.NoError(t, err)
	for i := range accounts {
		accounts[i].ID = "id-" + string(accounts[i].Role)
	}
	accounts = append(accounts, ledger.Account{ID: "rent", Code: "4100", Name: "Rent", Type: ledger.Expenses})
	b := &books{}
	f := &fixture{
		books: b,
		index: &index{ids: map[posting.SourceType][]string{}, owners: map[string]string{}, problems: map[string]*postingapp.Problem{}, books: b},
		chart: &chart{accounts: accounts, setup: &ledger.Setup{TenantID: tenantID}},
		docs: &docs{invoices: map[string]*invoices.Invoice{}, documents: map[string]*incoming.Document{},
			txs: map[string]*banking.Transaction{}, accounts: map[string]*banking.Summary{},
			pays: map[string][]banking.LinkedPayment{}, allocs: map[string][]banking.Allocation{}},
		stock:  &stockFake{moves: map[string][]posting.Movement{}},
		rates:  &ratesFake{},
		vat:    &vatCodesFake{codes: []vat.Code{{ID: "high", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}}}},
		outbox: &eventrecordtest.Outbox{},
	}
	f.svc = postingapp.NewService(postingapp.Deps{
		DB: mockDB(t), Poster: b, Entries: b, Index: f.index, Chart: f.chart, Setups: f.chart, Settings: shop{},
		Invoices: f.docs, Documents: docReader{f.docs}, Bank: f.docs, Matches: f.docs, Stock: f.stock, Rates: f.rates, VATCodes: f.vat,
		Outbox: f.outbox, Now: func() time.Time { return now },
	})
	return f
}

func issued(id string, amount int64) *invoices.Invoice {
	d := day
	return &invoices.Invoice{ID: id, Number: "2026-0001", Status: invoices.Issued, IssueDate: &d, Currency: "EUR", CustomerID: ptr("cust"),
		Lines: []invoices.Line{{Description: "x", QuantityMilli: 1000, UnitPriceMinor: amount, VATCodeID: ptr("high"), VATRateBasisPoints: 2100}}}
}

func TestSync_postsAnIssuedInvoiceOnceAndAgainWhenItChanges(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.Len(t, f.books.entries, 1, "posting again changes nothing")
	e := f.books.entries[0]
	assert.Equal(t, &journal.Source{Type: "sales_invoice", ID: "inv-1", Version: 1}, e.Source)
	assert.Equal(t, int64(12100), e.Total())
	assert.Equal(t, "id-debtors", e.Lines[0].AccountID)
	assert.Equal(t, ptr("cust"), e.Lines[0].CustomerID)

	f.docs.invoices["inv-1"] = issued("inv-1", 20000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.Len(t, f.books.entries, 3, "reversed, then posted again")
	assert.Equal(t, journal.KindReversal, f.books.entries[1].Kind)
	assert.Equal(t, day, f.books.entries[1].Date, "the reversal is dated like the entry it cancels")
	assert.Equal(t, 2, f.books.entries[2].Source.Version)
	assert.Equal(t, int64(24200), f.books.entries[2].Total())
}

func TestSync_invoiceOnSalesIsReversedAndPostedAgainOnItsCodesRevenueAccount(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.Len(t, f.books.entries, 1)
	assert.Equal(t, "id-sales", f.books.entries[0].Lines[1].AccountID)

	f.chart.accounts = append(f.chart.accounts, ledger.Account{ID: "omzet-1a", Code: "8002010", Type: ledger.Revenue})
	f.vat.codes[0].RevenueAccountID = ptr("omzet-1a")
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))

	require.Len(t, f.books.entries, 3, "reversed, then posted again")
	assert.Equal(t, "id-sales", f.books.entries[0].Lines[1].AccountID, "the posted entry is not edited")
	assert.Equal(t, journal.KindReversal, f.books.entries[1].Kind)
	assert.Equal(t, "omzet-1a", f.books.entries[2].Lines[1].AccountID)
	assert.Equal(t, int64(-10000), f.books.entries[2].Lines[1].AmountMinor)
}

func TestSync_changeInALockedPeriodIsCorrectedInTheFirstOpenOne(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))

	lockTo := day.AddDate(0, 0, 2)
	f.books.lock = periods.Lock{VATTo: &lockTo}
	f.docs.invoices["inv-1"] = issued("inv-1", 20000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.Len(t, f.books.entries, 3)
	firstOpen := lockTo.AddDate(0, 0, 1)
	assert.Equal(t, firstOpen, f.books.entries[1].Date, "reversed on the first open day")
	assert.Equal(t, firstOpen, f.books.entries[2].Date, "posted again on the first open day")

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	assert.Len(t, f.books.entries, 3, "the moved entry stands")
}

func TestSync_withoutAChartNothingPosts(t *testing.T) {
	f := setUp(t)
	f.chart.setup = nil
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	assert.Empty(t, f.books.entries)
}

// A chart the shop has not started bookkeeping on posts nothing, and
// leaves the document unchecked for the catch-up after it starts.
func TestSync_heldChartPostsNothingUntilStarted(t *testing.T) {
	f := setUp(t)
	f.chart.setup.Held = true
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	assert.Empty(t, f.books.entries)
	assert.Empty(t, f.index.checked, "not marked checked: the catch-up after starting posts it")

	f.chart.setup.Held = false
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	assert.Len(t, f.books.entries, 1)
}

func TestSync_reopenedDocumentIsReversed(t *testing.T) {
	f := setUp(t)
	d := day
	doc := &incoming.Document{ID: "doc-1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, SupplierID: ptr("sup"),
		Reference: "F-1", DocumentDate: &d, Currency: "EUR",
		Lines: []incoming.Line{{Description: "rent", QuantityMilli: 1000, UnitPriceMinor: 50000, VATCodeID: ptr("in-high"),
			VATRateBasisPoints: 2100, LedgerAccountID: ptr("rent")}}}
	f.docs.documents["doc-1"] = doc

	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-1"))
	require.Len(t, f.books.entries, 1)
	assert.Equal(t, "rent", f.books.entries[0].Lines[0].AccountID)
	assert.Equal(t, ptr("sup"), f.books.entries[0].Lines[2].SupplierID)

	doc.Status = incoming.Draft
	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-1"))
	require.Len(t, f.books.entries, 2)
	assert.Equal(t, "e1", f.books.entries[1].ReversesID)
}

func TestSync_problemIsRecordedAndClearedOnceSolved(t *testing.T) {
	f := setUp(t)
	inv := issued("inv-1", 10000)
	inv.Currency = "USD"
	f.docs.invoices["inv-1"] = inv

	err := f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1")
	require.ErrorIs(t, err, posting.ErrExchangeRateMissing, "returned too, so the event is retried and then dead-lettered")
	list, err := f.svc.Problems(shopCtx())
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "POSTING_EXCHANGE_RATE_MISSING", list[0].Code)
	assert.Contains(t, f.outbox.Subjects(), "bookkeeping.posting.failed")

	after, err := f.svc.Retry(shopCtx(), list[0].ID)
	require.NoError(t, err)
	require.NotNil(t, after)
	assert.Equal(t, 2, after.Attempts)

	inv.Currency = "EUR"
	after, err = f.svc.Retry(shopCtx(), list[0].ID)
	require.NoError(t, err)
	assert.Nil(t, after, "posted: the problem is gone")
	assert.Len(t, f.books.entries, 1)

	_, err = f.svc.Retry(shopCtx(), "nope")
	assert.ErrorIs(t, err, postingapp.ErrProblemNotFound)
}

func TestSync_paymentsTypedInAndFromTheBank(t *testing.T) {
	f := setUp(t)
	inv := issued("inv-1", 10000)
	inv.Payments = []invoices.Payment{
		{ID: "pay-1", InvoiceID: "inv-1", PaidOn: day, AmountMinor: 5000},
		{ID: "pay-2", InvoiceID: "inv-1", PaidOn: day, AmountMinor: 7100, BankTransactionID: ptr("tx-1"), BankLink: "manual"},
	}
	f.docs.invoices["inv-1"] = inv
	f.index.owners["pay-1"], f.index.owners["pay-2"] = "inv-1", "inv-1"

	require.NoError(t, f.svc.Sync(shopCtx(), posting.InvoicePayment, "pay-1"))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.InvoicePayment, "pay-2"))
	require.Len(t, f.books.entries, 1, "a payment from the bank posts with its transaction")
	assert.Equal(t, "id-suspense", f.books.entries[0].Lines[0].AccountID)

	f.docs.accounts["acc-1"] = &banking.Summary{Account: banking.Account{ID: "acc-1", Currency: "EUR", LedgerAccountID: ptr("id-bank")}}
	f.docs.txs["tx-1"] = &banking.Transaction{ID: "tx-1", AccountID: "acc-1", BookingDate: day, AmountMinor: 8000, CounterpartyName: "Jan Voorbeeld"}
	f.docs.pays["tx-1"] = []banking.LinkedPayment{{Kind: banking.TargetInvoice, PaymentID: "pay-2", TargetID: "inv-1", AmountMinor: 7100}}
	f.docs.accounts["acc-2"] = &banking.Summary{Account: banking.Account{ID: "acc-2", Currency: "EUR", LedgerAccountID: ptr("id-cash")}}
	f.docs.allocs["tx-1"] = []banking.Allocation{{AmountMinor: 400, CounterAccountID: ptr("acc-2")}}

	require.NoError(t, f.svc.Sync(shopCtx(), posting.BankTransaction, "tx-1"))
	require.Len(t, f.books.entries, 2)
	tx := f.books.entries[1]
	assert.Equal(t, "Jan Voorbeeld", tx.Description)
	var got []string
	for _, l := range tx.Lines {
		got = append(got, fmt.Sprintf("%s %d", l.AccountID, l.AmountMinor))
	}
	assert.Equal(t, []string{"id-bank 8000", "id-debtors -7100", "id-cash -400", "id-suspense -500"}, got)
	assert.Equal(t, ptr("cust"), tx.Lines[1].CustomerID)

	delete(f.docs.txs, "tx-1")
	require.NoError(t, f.svc.Sync(shopCtx(), posting.BankTransaction, "tx-1"))
	assert.Len(t, f.books.entries, 3, "a transaction gone is reversed")
}

func TestSync_paymentPaidElsewherePostsOnItsAccount(t *testing.T) {
	f := setUp(t)
	inv := issued("inv-1", 10000)
	inv.Payments = []invoices.Payment{{ID: "pay-1", InvoiceID: "inv-1", PaidOn: day, AmountMinor: 3, LedgerAccountID: ptr("id-rounding")}}
	f.docs.invoices["inv-1"] = inv
	f.index.owners["pay-1"] = "inv-1"

	require.NoError(t, f.svc.Sync(shopCtx(), posting.InvoicePayment, "pay-1"))
	require.Len(t, f.books.entries, 1)
	assert.Equal(t, "id-rounding", f.books.entries[0].Lines[0].AccountID, "not the suspense account: no bank transaction will come")
	assert.Equal(t, int64(3), f.books.entries[0].Lines[0].AmountMinor)
}

func TestSyncAll_postsWhatIsMissingAndReversesWhatIsGone(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	f.docs.invoices["inv-2"] = issued("inv-2", 20000)
	usd := issued("inv-3", 100)
	usd.Currency = "USD"
	f.docs.invoices["inv-3"] = usd
	f.index.ids[posting.SalesInvoice] = []string{"inv-1", "inv-2", "inv-3"}

	n, err := f.svc.SyncAll(shopCtx(), false)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "one could not be posted; the others still were")
	assert.Len(t, f.books.auto(), 2)

	delete(f.docs.invoices, "inv-2")
	f.index.ids[posting.SalesInvoice] = []string{"inv-1", "inv-3"}
	n, err = f.svc.SyncAll(shopCtx(), true, posting.SalesInvoice)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	require.Len(t, f.books.entries, 3)
	assert.Equal(t, journal.KindReversal, f.books.entries[2].Kind, "the posting of the deleted invoice is reversed")
}

func TestRequestCatchUpAndStatus(t *testing.T) {
	f := setUp(t)
	require.NoError(t, f.svc.RequestCatchUp(shopCtx(), false))
	assert.Contains(t, f.outbox.Subjects(), "bookkeeping.posting.catch_up_requested")

	st, err := f.svc.Status(shopCtx())
	require.NoError(t, err)
	assert.Equal(t, postingapp.Status{Ledger: true}, st)

	f.chart.setup = nil
	assert.ErrorIs(t, f.svc.RequestCatchUp(shopCtx(), false), ledger.ErrNotSetUp)
}

func TestRunner_catchesUpEveryShop(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	f.index.ids[posting.SalesInvoice] = []string{"inv-1"}
	require.NoError(t, f.svc.Runner().Run(context.Background()))
	assert.Len(t, f.books.entries, 1)
}

// A merge moves the invoices of the customer removed onto the one kept;
// posting the invoice again reverses the entry naming the removed one
// and posts it naming the one kept. Every account's balance stays as it
// was, the journal stays balanced, and only the reversed pair names the
// removed customer.
func TestSync_anInvoiceOfAMergedCustomerIsPostedAgainNamingTheOneKept(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	before := map[string]int64{}
	for _, l := range f.books.entries[0].Lines {
		before[l.AccountID] += l.AmountMinor
	}

	merged := issued("inv-1", 10000)
	merged.CustomerID = ptr("kept")
	f.docs.invoices["inv-1"] = merged
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.Len(t, f.books.entries, 3, "reversed, then posted again")

	after := map[string]int64{}
	var sum int64
	for _, e := range f.books.entries {
		for _, l := range e.Lines {
			after[l.AccountID] += l.AmountMinor
			sum += l.AmountMinor
		}
	}
	assert.Zero(t, sum, "the journal stays balanced")
	assert.Equal(t, before, after, "no account's balance moves")
	assert.Equal(t, journal.KindReversal, f.books.entries[1].Kind)
	assert.Equal(t, ptr("cust"), f.books.entries[1].Lines[0].CustomerID)
	assert.Equal(t, ptr("kept"), f.books.entries[2].Lines[0].CustomerID)
}

// An invoice copied from an order posts the amounts it was charged:
// debtors the order's total, VAT the lines' VAT as charged (issue #116).
func TestSync_anInvoiceCopiedFromAnOrderPostsItsAmountsAsCharged(t *testing.T) {
	f := setUp(t)
	inv := issued("inv-1", 0)
	inv.Lines = nil
	for _, a := range [][3]int64{{1, 450, 40}, {5, 913, 82}, {2, 732, 66}} {
		l := invoices.Line{Description: "x", QuantityMilli: a[0] * 1000, VATCodeID: ptr("high"), VATRateBasisPoints: 900}
		l.SetCopied(a[1], a[2], false)
		inv.Lines = append(inv.Lines, l)
	}
	f.docs.invoices["inv-1"] = inv

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))

	require.Len(t, f.books.entries, 1)
	e := f.books.entries[0]
	require.Len(t, e.Lines, 3)
	assert.Equal(t, "id-debtors", e.Lines[0].AccountID)
	assert.Equal(t, int64(2095+188), e.Lines[0].AmountMinor, "the order's total")
	assert.Equal(t, int64(-2095), e.Lines[1].AmountMinor, "revenue: the lines' net")
	assert.Equal(t, int64(-188), e.Lines[2].AmountMinor, "VAT: the lines' VAT, not 20.95 x 9% = 1.89")
}
