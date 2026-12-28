package paymentmoves_test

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

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/application/paymentmoves"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #325: moving booked payments to the right money account.

func manyTx(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 30; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func ctx() context.Context {
	return tenant.WithTenantID(context.Background(), "00000000-0000-4000-8000-0000000000aa")
}

func str(s string) *string { return &s }

type fakeAccounts map[string]*banking.Summary

func (f fakeAccounts) GetAccount(_ context.Context, id string) (*banking.Summary, error) {
	if a, ok := f[id]; ok {
		return a, nil
	}
	return nil, banking.ErrNotFound
}

// fakeLock is the lock a test sets, read when the service asks.
type fakeLock struct{ l *periods.Lock }

func (f fakeLock) Lock(context.Context) (periods.Lock, error) { return *f.l, nil }

// fakeMoves keeps each payment's ledger account.
type fakeMoves struct {
	payments map[string]*invoices.BookedPayment
	account  map[string]string
	gotF     invoices.PaymentMoveFilter
	err      error
}

func (f *fakeMoves) BookedOn(_ context.Context, ledger string, filter invoices.PaymentMoveFilter, _ int) ([]invoices.BookedPayment, bool, error) {
	f.gotF = filter
	var out []invoices.BookedPayment
	for _, id := range []string{"p-1", "p-2", "p-3"} {
		if p, ok := f.payments[id]; ok && f.account[id] == ledger {
			out = append(out, *p)
		}
	}
	return out, false, nil
}

func (f *fakeMoves) Move(_ context.Context, id, from, to string) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	p, ok := f.payments[id]
	if !ok || f.account[id] != from || p.InPayout {
		return "", false, nil
	}
	f.account[id] = to
	return p.InvoiceID, true, nil
}

func (f *fakeMoves) InPayout(_ context.Context, id string) (bool, error) {
	p, ok := f.payments[id]
	return ok && p.InPayout, nil
}

type setup struct {
	moves  *fakeMoves
	outbox *eventrecordtest.Outbox
	lock   periods.Lock
	svc    *paymentmoves.Service
}

func newSetup(t *testing.T) *setup {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	s := &setup{outbox: &eventrecordtest.Outbox{}, moves: &fakeMoves{
		payments: map[string]*invoices.BookedPayment{
			"p-1": {PaymentID: "p-1", InvoiceID: "inv-1", InvoiceNumber: "2026-0001", PaidOn: day(2), AmountMinor: 1210, Currency: "EUR"},
			"p-2": {PaymentID: "p-2", InvoiceID: "inv-2", InvoiceNumber: "2026-0002", PaidOn: day(3), AmountMinor: 500, Currency: "EUR"},
			"p-3": {PaymentID: "p-3", InvoiceID: "inv-3", InvoiceNumber: "2026-0003", PaidOn: day(4), AmountMinor: 900, Currency: "EUR", InPayout: true},
		},
		account: map[string]string{"p-1": "ledger-stripe", "p-2": "ledger-stripe", "p-3": "ledger-stripe"},
	}}
	accounts := fakeAccounts{
		"fa-stripe":  {Account: banking.Account{ID: "fa-stripe", Name: "Stripe", Currency: "EUR", LedgerAccountID: str("ledger-stripe")}, BalanceMinor: 5000},
		"fa-revolut": {Account: banking.Account{ID: "fa-revolut", Name: "Revolut", Currency: "EUR", LedgerAccountID: str("ledger-revolut")}, BalanceMinor: -800},
		"fa-usd":     {Account: banking.Account{ID: "fa-usd", Currency: "USD", LedgerAccountID: str("ledger-usd")}},
		"fa-new":     {Account: banking.Account{ID: "fa-new", Currency: "EUR"}},
	}
	s.svc = paymentmoves.NewService(manyTx(t), accounts, s.moves, fakeLock{&s.lock}, s.outbox)
	return s
}

var november = invoices.PaymentMoveFilter{From: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}

func TestPreview(t *testing.T) {
	s := newSetup(t)
	filed := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	s.lock = periods.Lock{VATTo: &filed}

	p, err := s.svc.Preview(ctx(), "fa-stripe", "fa-revolut", november)

	require.NoError(t, err)
	assert.Equal(t, "EUR", s.moves.gotF.Currency, "only payments in the accounts' currency")
	require.Len(t, p.Payments, 3)
	assert.Equal(t, 2, p.Count)
	assert.Equal(t, int64(1710), p.TotalMinor)
	assert.Equal(t, int64(5000), p.From.BalanceMinor)
	assert.Equal(t, int64(5000-1710), p.From.AfterMinor)
	assert.Equal(t, int64(-800+1710), p.To.AfterMinor)
	assert.True(t, p.Payments[0].Locked)
	assert.Equal(t, time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), p.Payments[0].BooksOn, "the first open day")
	assert.False(t, p.Payments[1].Locked)
	assert.Equal(t, p.Payments[1].PaidOn, p.Payments[1].BooksOn)
	assert.ErrorIs(t, p.Payments[2].Err, invoices.ErrPaymentInPayout)
	assert.Empty(t, s.outbox.Events, "nothing written")
	assert.Equal(t, "ledger-stripe", s.moves.account["p-1"])
}

func TestPreview_checksTheAccounts(t *testing.T) {
	cases := map[string]struct {
		from, to string
		want     error
	}{
		"same":         {"fa-stripe", "fa-stripe", invoices.ErrPaymentMoveAccounts},
		"none":         {"", "fa-stripe", invoices.ErrPaymentMoveAccounts},
		"not in books": {"fa-stripe", "fa-new", invoices.ErrPaymentMoveNoLedger},
		"currency":     {"fa-stripe", "fa-usd", invoices.ErrPaymentMoveCurrency},
		"unknown":      {"fa-stripe", "fa-gone", banking.ErrNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := newSetup(t).svc.Preview(ctx(), tc.from, tc.to, november)
			assert.ErrorIs(t, err, tc.want)
		})
	}
	_, err := newSetup(t).svc.Preview(ctx(), "fa-stripe", "fa-revolut", invoices.PaymentMoveFilter{})
	assert.ErrorIs(t, err, invoices.ErrPaymentMoveRange)
}

func TestMove(t *testing.T) {
	s := newSetup(t)

	out, err := s.svc.Move(ctx(), "fa-stripe", "fa-revolut", []string{"p-1", "p-3", "p-gone"})

	require.NoError(t, err)
	require.Len(t, out, 3)
	assert.NoError(t, out[0].Err)
	assert.ErrorIs(t, out[1].Err, invoices.ErrPaymentInPayout)
	assert.ErrorIs(t, out[2].Err, invoices.ErrPaymentNotOnAccount)
	assert.Equal(t, "ledger-revolut", s.moves.account["p-1"])
	assert.Equal(t, "ledger-stripe", s.moves.account["p-3"], "a payout's payment stays")
	ev, err := s.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, events.InvoicePaymentAccountChanged.Subject, ev.Subject)
	assert.Equal(t, "inv-1", ev.Data()["invoice_id"])
	assert.Equal(t, "fa-stripe", ev.Data()["from_account_id"])
	assert.Equal(t, "fa-revolut", ev.Data()["to_account_id"])
	assert.Equal(t, [2]any{"ledger-stripe", "ledger-revolut"}, ev.Changes()["ledger_account_id"])

	again, err := s.svc.Move(ctx(), "fa-stripe", "fa-revolut", []string{"p-1"})
	require.NoError(t, err)
	assert.ErrorIs(t, again[0].Err, invoices.ErrPaymentNotOnAccount, "run twice, nothing moves twice")
	assert.Len(t, s.outbox.Events, 1)
}

func TestMove_aFailureIsToldAndTheRunGoesOn(t *testing.T) {
	s := newSetup(t)
	s.moves.err = errors.New("db down")
	out, err := s.svc.Move(ctx(), "fa-stripe", "fa-revolut", []string{"p-1", "p-2"})
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.ErrorContains(t, out[0].Err, "db down")
	assert.ErrorContains(t, out[1].Err, "db down")
	assert.Empty(t, s.outbox.Events)
}

func TestMove_size(t *testing.T) {
	s := newSetup(t)
	_, err := s.svc.Move(ctx(), "fa-stripe", "fa-revolut", nil)
	assert.ErrorIs(t, err, invoices.ErrPaymentMoveEmpty)
	_, err = s.svc.Move(ctx(), "fa-stripe", "fa-revolut", make([]string, invoices.MaxPaymentMoves+1))
	assert.ErrorIs(t, err, invoices.ErrPaymentMoveTooMany)
	_, err = s.svc.Move(ctx(), "fa-stripe", "fa-stripe", []string{"p-1"})
	assert.ErrorIs(t, err, invoices.ErrPaymentMoveAccounts)
}
