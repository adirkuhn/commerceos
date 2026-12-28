package suspense_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appsuspense "github.com/adirkuhn/commerceos/application/suspense"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suspense"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func ctx() context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerOwner)
}

// anyTx answers any number of tenant transactions.
func anyTx(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 200; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// --- fakes ---

type reader struct {
	payments  []suspense.Payment
	filter    suspense.Filter
	sinceAsk  []*time.Time
	bank, pay suspense.Totals
	err       error
}

func (r *reader) WaitingPayments(_ context.Context, f suspense.Filter) ([]suspense.Payment, int, error) {
	r.filter = f
	return r.payments, len(r.payments), r.err
}
func (r *reader) WaitingPayment(_ context.Context, kind suspense.PaymentKind, id string) (suspense.Payment, error) {
	for _, p := range r.payments {
		if p.Kind == kind && p.ID == id {
			return p, nil
		}
	}
	return suspense.Payment{}, suspense.ErrPaymentNotFound
}
func (r *reader) PaymentTotals(_ context.Context, since *time.Time) (suspense.Totals, error) {
	r.sinceAsk = append(r.sinceAsk, since)
	return r.pay, r.err
}
func (r *reader) BankTotals(_ context.Context, since *time.Time) (suspense.Totals, error) {
	r.sinceAsk = append(r.sinceAsk, since)
	return r.bank, r.err
}

type chart []ledger.Account

func (c chart) List(context.Context) ([]ledger.Account, error) { return c, nil }

type balances []journal.Balance

func (b balances) TrialBalance(_ context.Context, _, _, _ *time.Time) ([]journal.Balance, error) {
	return b, nil
}

type locks struct{ l periods.Lock }

func (l locks) Lock(context.Context) (periods.Lock, error) { return l.l, nil }

type suggester struct {
	best  map[string]*banking.TransactionSuggestion
	asked []string
}

func (s *suggester) Best(_ context.Context, kind suspense.PaymentKind, documentID string) (*banking.TransactionSuggestion, error) {
	s.asked = append(s.asked, string(kind)+":"+documentID)
	return s.best[documentID], nil
}

type booker struct {
	booked []string
	err    error
}

func (b *booker) BookPaymentOn(_ context.Context, kind suspense.PaymentKind, documentID, paymentID, accountID string) error {
	if b.err != nil {
		return b.err
	}
	b.booked = append(b.booked, string(kind)+":"+documentID+":"+paymentID+">"+accountID)
	return nil
}

type fixture struct {
	svc       *appsuspense.Service
	reader    *reader
	suggester *suggester
	booker    *booker
}

var booksFrom = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

func setUp(t *testing.T) *fixture {
	f := &fixture{
		reader: &reader{payments: []suspense.Payment{
			{Kind: suspense.InvoicePayment, ID: "p1", DocumentID: "inv-1", DocumentLabel: "2026-0001", AmountMinor: 1000},
			{Kind: suspense.IncomingPayment, ID: "p2", DocumentID: "doc-1", DocumentLabel: "INV-9", AmountMinor: 400},
		}},
		suggester: &suggester{best: map[string]*banking.TransactionSuggestion{}},
		booker:    &booker{},
	}
	f.svc = appsuspense.NewService(appsuspense.Deps{
		DB: anyTx(t), Reader: f.reader, Locks: locks{periods.Lock{BooksFrom: &booksFrom}},
		Chart: chart{
			{ID: "susp", Role: ledger.RoleSuspense, Type: ledger.CurrentLiabilities},
			{ID: "bank", Role: ledger.RoleBank, Type: ledger.LiquidAssets},
			{ID: "private", Type: ledger.Equity, Name: "Private A"},
		},
		Balances: balances{
			{AccountID: "bank", OpeningMinor: 5, DebitMinor: 999},
			{AccountID: "susp", OpeningMinor: 100, DebitMinor: 700, CreditMinor: 150},
		},
		Suggester: f.suggester, Booker: f.booker,
	})
	return f
}

// --- Summary ---

func TestSummary_splits_the_suspense_balance_from_the_books_start(t *testing.T) {
	f := setUp(t)
	f.reader.bank = suspense.Totals{Count: 3, MoneyInMinor: 150}
	f.reader.pay = suspense.Totals{Count: 2, MoneyInMinor: 600}

	s, err := f.svc.Summary(ctx())

	require.NoError(t, err)
	want := suspense.NewSummary(650, f.reader.bank, f.reader.pay)
	want.AccountID = "susp"
	assert.Equal(t, want, s)
	assert.Equal(t, []*time.Time{&booksFrom, &booksFrom}, f.reader.sinceAsk, "what is before the books start is not on the account")
}

func TestSummary_of_books_without_a_suspense_account_is_its_lists(t *testing.T) {
	f := setUp(t)
	f.svc = appsuspense.NewService(appsuspense.Deps{DB: anyTx(t), Reader: f.reader, Locks: locks{},
		Chart: chart{}, Balances: balances{}, Suggester: f.suggester, Booker: f.booker})
	f.reader.pay = suspense.Totals{Count: 1, MoneyInMinor: 10}

	s, err := f.svc.Summary(ctx())

	require.NoError(t, err)
	assert.Equal(t, int64(0), s.BalanceMinor)
	assert.Equal(t, 1, s.Payments.Count)
	assert.Equal(t, []*time.Time{nil, nil}, f.reader.sinceAsk)
}

func TestSummary_passes_a_read_error_on(t *testing.T) {
	f := setUp(t)
	f.reader.err = errors.New("db down")

	_, err := f.svc.Summary(ctx())

	assert.ErrorContains(t, err, "db down")
}

// --- WaitingPayments ---

func TestWaitingPayments_come_with_the_transaction_that_clearly_pays_them(t *testing.T) {
	f := setUp(t)
	tx := &banking.TransactionSuggestion{FoundTransaction: banking.FoundTransaction{Transaction: banking.Transaction{ID: "tx-9", AmountMinor: 1000}}, Best: true}
	f.suggester.best["inv-1"] = tx
	f.suggester.best["doc-1"] = &banking.TransactionSuggestion{Best: false}

	got, total, err := f.svc.WaitingPayments(ctx(), suspense.Filter{Direction: "in", Page: 2, PerPage: 10})

	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, got, 2)
	assert.Equal(t, "p1", got[0].Payment.ID)
	assert.Same(t, tx, got[0].Match)
	assert.Nil(t, got[1].Match, "only a transaction that clearly stands out is offered")
	assert.Equal(t, suspense.Filter{Direction: "in", Page: 2, PerPage: 10, Since: &booksFrom}, f.reader.filter)
	assert.Equal(t, []string{"invoice:inv-1", "incoming:doc-1"}, f.suggester.asked)
}

func TestWaitingPayments_bounds_the_page(t *testing.T) {
	f := setUp(t)

	_, _, err := f.svc.WaitingPayments(ctx(), suspense.Filter{Page: 0, PerPage: 1000})

	require.NoError(t, err)
	assert.Equal(t, 1, f.reader.filter.Page)
	assert.Equal(t, 100, f.reader.filter.PerPage)
}

func TestWaitingPayments_refuses_an_unknown_direction(t *testing.T) {
	f := setUp(t)

	_, _, err := f.svc.WaitingPayments(ctx(), suspense.Filter{Direction: "sideways"})

	assert.ErrorIs(t, err, appsuspense.ErrDirection)
}

// --- BookElsewhere ---

func TestBookElsewhere_books_the_waiting_payment_on_the_account_picked(t *testing.T) {
	f := setUp(t)

	err := f.svc.BookElsewhere(ctx(), suspense.IncomingPayment, "p2", "private")

	require.NoError(t, err)
	assert.Equal(t, []string{"incoming:doc-1:p2>private"}, f.booker.booked)
}

func TestBookElsewhere_refuses(t *testing.T) {
	cases := map[string]struct {
		kind    suspense.PaymentKind
		payment string
		account string
		want    error
	}{
		"an unknown kind":             {"order", "p1", "private", suspense.ErrPaymentKind},
		"a payment not waiting":       {suspense.InvoicePayment, "gone", "private", suspense.ErrPaymentNotFound},
		"the bank":                    {suspense.InvoicePayment, "p1", "bank", suspense.ErrAccountNotForPayment},
		"the suspense account":        {suspense.InvoicePayment, "p1", "susp", suspense.ErrAccountNotForPayment},
		"an account not in the books": {suspense.InvoicePayment, "p1", "nope", suspense.ErrAccountNotForPayment},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := setUp(t)
			err := f.svc.BookElsewhere(ctx(), c.kind, c.payment, c.account)
			assert.ErrorIs(t, err, c.want)
			assert.Empty(t, f.booker.booked)
		})
	}
}

func TestBookElsewhere_passes_the_books_refusal_on(t *testing.T) {
	f := setUp(t)
	f.booker.err = periods.ErrLocked

	err := f.svc.BookElsewhere(ctx(), suspense.InvoicePayment, "p1", "private")

	assert.ErrorIs(t, err, periods.ErrLocked)
}
