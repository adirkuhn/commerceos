package invoices_test

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

// newMockGormDB answers one tenant transaction (begin, set_config, commit).
func newMockGormDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.ExpectBegin()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type memInvoices struct {
	byID     map[string]invoices.Invoice
	payments map[string][]invoices.Payment
	counter  map[string]int
	err      error
	// payErr fails saving a payment.
	payErr error
	// lastFilter is what List was last asked for.
	lastFilter invoices.Filter
	// locked are the invoices read for update, in order.
	locked []string
	// stateFilter and stateToday are what StatePage was last asked for;
	// stateErr fails it.
	stateFilter invoices.Filter
	stateToday  time.Time
	stateErr    error
	// byIDs are the ids each ListByIDs read in full; byIDsErr fails it.
	byIDs    [][]string
	byIDsErr error
}

func newMemInvoices() *memInvoices {
	return &memInvoices{byID: map[string]invoices.Invoice{}, payments: map[string][]invoices.Payment{}, counter: map[string]int{}}
}

// read attaches what a real read joins in: payments, issued credit notes
// and the credited invoice's number.
func (m *memInvoices) read(inv invoices.Invoice) invoices.Invoice {
	inv.Payments = append([]invoices.Payment(nil), m.payments[inv.ID]...)
	inv.CreditNotes = nil
	for _, x := range m.byID {
		if x.CreditsInvoiceID != nil && *x.CreditsInvoiceID == inv.ID && x.Status == invoices.Issued {
			inv.CreditNotes = append(inv.CreditNotes, invoices.CreditNoteRef{ID: x.ID, Number: x.Number, IssueDate: *x.IssueDate, GrossMinor: x.Totals().Gross})
		}
	}
	if inv.CreditsInvoiceID != nil {
		inv.CreditsNumber = m.byID[*inv.CreditsInvoiceID].Number
	}
	return inv
}

func (m *memInvoices) AddPayment(_ context.Context, p *invoices.Payment) error {
	if m.payErr != nil {
		return m.payErr
	}
	p.ID = fmt.Sprintf("pay-%d", len(m.payments[p.InvoiceID])+1)
	m.payments[p.InvoiceID] = append(m.payments[p.InvoiceID], *p)
	return nil
}

func (m *memInvoices) DeletePayment(_ context.Context, invoiceID, paymentID string) error {
	for i, p := range m.payments[invoiceID] {
		if p.ID == paymentID {
			m.payments[invoiceID] = append(m.payments[invoiceID][:i], m.payments[invoiceID][i+1:]...)
			return nil
		}
	}
	return invoices.ErrPaymentNotFound
}

func (m *memInvoices) BookPayment(_ context.Context, p invoices.Payment) error {
	for i, x := range m.payments[p.InvoiceID] {
		if x.ID == p.ID {
			m.payments[p.InvoiceID][i] = p
			return nil
		}
	}
	return invoices.ErrPaymentNotFound
}

func (m *memInvoices) Create(_ context.Context, inv *invoices.Invoice) error {
	if m.err != nil {
		return m.err
	}
	if inv.SalesOrderID != nil {
		for _, x := range m.byID {
			if x.SalesOrderID != nil && *x.SalesOrderID == *inv.SalesOrderID {
				return invoices.ErrOrderAlreadyInvoiced
			}
		}
	}
	inv.ID = "inv-" + string(rune('a'+len(m.byID)))
	m.byID[inv.ID] = *inv
	return nil
}
func (m *memInvoices) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	inv, ok := m.byID[id]
	if !ok {
		return nil, invoices.ErrNotFound
	}
	inv = m.read(inv)
	return &inv, nil
}
func (m *memInvoices) GetForUpdate(ctx context.Context, id string) (*invoices.Invoice, error) {
	m.locked = append(m.locked, id)
	return m.Get(ctx, id)
}
func (m *memInvoices) Update(_ context.Context, inv *invoices.Invoice) error {
	if _, ok := m.byID[inv.ID]; !ok {
		return invoices.ErrNotFound
	}
	m.byID[inv.ID] = *inv
	return nil
}
func (m *memInvoices) Delete(_ context.Context, id string) error {
	delete(m.byID, id)
	return nil
}
func (m *memInvoices) List(_ context.Context, f invoices.Filter) ([]invoices.Invoice, error) {
	m.lastFilter = f
	out := []invoices.Invoice{}
	for _, v := range m.byID {
		if (f.Status != "" && v.Status != f.Status) || (f.WithoutCreditNotes && v.IsCreditNote()) {
			continue
		}
		out = append(out, m.read(v))
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out, nil
}
func (m *memInvoices) Count(ctx context.Context, f invoices.Filter) (int, error) {
	list, err := m.List(ctx, f)
	return len(list), err
}

// StatePage works the state out with Settlement, over List's order.
func (m *memInvoices) StatePage(ctx context.Context, f invoices.Filter, state invoices.PaymentState, today time.Time) ([]string, int, error) {
	m.stateFilter, m.stateToday = f, today
	if m.stateErr != nil {
		return nil, 0, m.stateErr
	}
	list, err := m.List(ctx, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true})
	if err != nil {
		return nil, 0, err
	}
	var ids []string
	for _, inv := range list {
		if inv.Settlement(today).State == state {
			ids = append(ids, inv.ID)
		}
	}
	per := f.PerPage
	if per <= 0 {
		per = 500
	}
	from := min(max(f.Page-1, 0)*per, len(ids))
	return ids[from:min(from+per, len(ids))], len(ids), nil
}

func (m *memInvoices) ListByIDs(_ context.Context, ids []string) ([]invoices.Invoice, error) {
	m.byIDs = append(m.byIDs, append([]string(nil), ids...))
	if m.byIDsErr != nil {
		return nil, m.byIDsErr
	}
	out := []invoices.Invoice{}
	for _, id := range ids {
		if inv, ok := m.byID[id]; ok {
			out = append(out, m.read(inv))
		}
	}
	return out, nil
}

func (m *memInvoices) FindBySalesOrder(_ context.Context, id string) (*invoices.Invoice, error) {
	for _, v := range m.byID {
		if v.SalesOrderID != nil && *v.SalesOrderID == id {
			r := m.read(v)
			return &r, nil
		}
	}
	return nil, invoices.ErrNotFound
}
func (m *memInvoices) NextNumber(_ context.Context, format string, year int) (int, error) {
	m.counter[series(format, year)]++
	return m.counter[series(format, year)], nil
}

func (m *memInvoices) PeekNumber(_ context.Context, format string, year int) (int, error) {
	return m.counter[series(format, year)] + 1, nil
}

// series names a number series in the counter.
func series(format string, year int) string { return fmt.Sprintf("%s|%d", format, year) }

// standard is year's series of the standard number format.
func standard(year int) string { return series(workflows.StandardNumberFormat, year) }

type stubCustomers map[string]customersDomain.Customer

func (s stubCustomers) FindByID(_ context.Context, id string) (*customersDomain.Customer, error) {
	c, ok := s[id]
	if !ok {
		return nil, customersDomain.ErrCustomerNotFound
	}
	return &c, nil
}

type stubOrders struct {
	order oms.SalesOrder
	lines []oms.SalesOrderLineItem
}

func (s stubOrders) FindByID(_ context.Context, id string) (*oms.SalesOrder, error) {
	if id != s.order.ID {
		return nil, oms.ErrSalesOrderNotFound
	}
	o := s.order
	return &o, nil
}
func (s stubOrders) GetForUpdate(ctx context.Context, id string) (*oms.SalesOrder, error) {
	return s.FindByID(ctx, id)
}
func (s stubOrders) ListAllBySalesOrder(context.Context, string) ([]oms.SalesOrderLineItem, error) {
	return s.lines, nil
}

type stubVAT struct{ codes []vat.Code }

func (s stubVAT) List(context.Context) ([]vat.Code, error)    { return s.codes, nil }
func (s stubVAT) CreateAll(context.Context, []vat.Code) error { return nil }

func dutchCodes() stubVAT {
	codes := vat.SeedFor("NL", "en")
	for i := range codes {
		codes[i].ID = codes[i].Key
	}
	return stubVAT{codes: codes}
}

type stubShop struct{ s settingsDomain.TenantSettings }

func (s stubShop) Get(context.Context) (*settingsDomain.TenantSettings, error)  { return &s.s, nil }
func (s stubShop) Upsert(context.Context, *settingsDomain.TenantSettings) error { return nil }

func dutchShop() stubShop {
	return stubShop{s: settingsDomain.TenantSettings{DefaultCurrency: "EUR", Language: locale.Dutch, DefaultTaxCountry: "NL"}}
}

func (m *memInvoices) SetExternalFile(_ context.Context, id string, file *invoices.ExternalFile) error {
	inv, ok := m.byID[id]
	if !ok || !inv.External {
		return invoices.ErrNotFound
	}
	inv.File = file
	m.byID[id] = inv
	return nil
}
