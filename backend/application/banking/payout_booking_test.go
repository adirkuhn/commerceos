package banking_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// memBooking is what booking payouts reads and writes, over the memRepo's
// transactions, the memMatch's allocations and the memPayouts.
type memBooking struct {
	repo     *memRepo
	match    *memMatch
	payouts  *memPayouts
	payments []banking.PaymentCandidate
	// unmatchedCalls counts the reads of payouts without a bank row.
	unmatchedCalls int
}

func (m *memBooking) linked() map[string]bool {
	out := map[string]bool{}
	for _, p := range m.payouts.all {
		for _, l := range p.Lines {
			if l.InvoicePaymentID != nil {
				out[*l.InvoicePaymentID] = true
			}
		}
	}
	return out
}

func (m *memBooking) PaymentCandidates(_ context.Context, _ string, from, to time.Time) ([]banking.PaymentCandidate, error) {
	taken := m.linked()
	var out []banking.PaymentCandidate
	for _, c := range m.payments {
		if !taken[c.ID] && !c.PaidOn.Before(from) && !c.PaidOn.After(to) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *memBooking) PayoutRowCandidates(_ context.Context, provider string, amounts []int64, from, to time.Time) ([]banking.PayoutRowCandidate, error) {
	claimed := map[string]bool{}
	for _, p := range m.payouts.all {
		if p.BankTransactionID != nil {
			claimed[*p.BankTransactionID] = true
		}
	}
	var out []banking.PayoutRowCandidate
	for _, t := range m.repo.txs {
		if t.AccountID == provider || t.BookingDate.Before(from) || t.BookingDate.After(to) {
			continue
		}
		for _, a := range amounts {
			if a != t.AmountMinor {
				continue
			}
			c := banking.PayoutRowCandidate{Transaction: t, Claimed: claimed[t.ID]}
			for _, al := range m.match.allocs {
				if al.TransactionID == t.ID && al.CounterAccountID != nil && *al.CounterAccountID == provider && al.AmountMinor == t.AmountMinor {
					c.AllocatedToProvider = true
				}
			}
			out = append(out, c)
			break
		}
	}
	return out, nil
}

func (m *memBooking) UnmatchedPayouts(_ context.Context, amounts []int64, from, to time.Time) ([]banking.ProviderPayout, error) {
	m.unmatchedCalls++
	var out []banking.ProviderPayout
	for _, p := range m.payouts.all {
		if p.BankTransactionID != nil || p.PaidOn.Before(from) || p.PaidOn.After(to) {
			continue
		}
		for _, a := range amounts {
			if a == p.Totals().NetMinor {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

func (m *memBooking) LinkLines(_ context.Context, links []banking.LineLink) error {
	for _, l := range links {
		for id, p := range m.payouts.all {
			for j := range p.Lines {
				if p.Lines[j].ID == l.LineID {
					if l.InvoicePaymentID != nil {
						p.Lines[j].InvoicePaymentID = l.InvoicePaymentID
					}
					if l.TransactionID != nil {
						p.Lines[j].TransactionID = l.TransactionID
					}
				}
			}
			m.payouts.all[id] = p
		}
	}
	return nil
}

func (m *memBooking) SetPayoutRows(_ context.Context, id string, bank, fee *string) error {
	p, ok := m.payouts.all[id]
	if !ok {
		return banking.ErrProviderPayoutNotFound
	}
	p.BankTransactionID, p.FeeTransactionID = bank, fee
	m.payouts.all[id] = p
	return nil
}

func (m *memBooking) RowsByKeys(_ context.Context, accountID string, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		for _, t := range m.repo.txs {
			if t.AccountID == accountID && t.DedupeKey == k {
				out[k] = t.ID
			}
		}
	}
	return out, nil
}

type fixedLock struct {
	lock periods.Lock
	err  error
}

func (f fixedLock) Lock(context.Context) (periods.Lock, error) { return f.lock, f.err }

type bookingDeps struct {
	payoutDeps
	match   *memMatch
	booking *memBooking
	stripe  banking.Account
	bank    banking.Account
}

func setupBooking(t *testing.T, lock fixedLock) (*bankingapp.Service, bookingDeps) {
	svc, md := setupMatch(t)
	p := &memPayouts{repo: md.repo, all: map[string]banking.ProviderPayout{}}
	b := &memBooking{repo: md.repo, match: md.match, payouts: p}
	md.match.feeAccount = "la-fees"
	svc = svc.WithPayouts(p).WithPayoutBooking(b, lock)
	stripe := stripeAccount(t, svc)
	ledgerID := "la-stripe"
	a := md.repo.accounts[stripe.ID]
	a.LedgerAccountID = &ledgerID
	md.repo.accounts[stripe.ID] = a
	bank, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	return svc, bookingDeps{payoutDeps: payoutDeps{deps: md.deps, payouts: p}, match: md.match, booking: b, stripe: a, bank: bank.Account}
}

func (d bookingDeps) bankRow(on string, amount int64) string {
	day, _ := time.Parse(time.DateOnly, on)
	id := d.repo.next("tx")
	d.repo.txs[id] = banking.Transaction{ID: id, TenantID: tenantID, AccountID: d.bank.ID, BookingDate: day, AmountMinor: amount,
		Source: banking.SourceManual, CreatedAt: day}
	return id
}

const bookingReport = "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,reporting_category,description,payment_intent_id\n" +
	"po_U1,2026-11-04 00:00:00,txn_1,2026-11-01 10:00:00,eur,100.00,1.65,charge,Order 1,pi_1\n" +
	"po_U1,2026-11-04 00:00:00,txn_2,2026-11-02 10:00:00,eur,-20.00,0.00,refund,Refund,\n" +
	"po_U1,2026-11-04 00:00:00,txn_3,2026-11-02 11:00:00,eur,-30.00,15.00,dispute,Chargeback,\n"

func TestImportPayouts_BooksEachPayoutOnce(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	day := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	d.booking.payments = []banking.PaymentCandidate{
		{ID: "pay-1", PaidOn: day("2026-11-01"), AmountMinor: 10000, Refs: []string{"pi_1"}},
		{ID: "pay-r", PaidOn: day("2026-11-03"), AmountMinor: -2000},
	}
	net := int64(10000 - 165 - 2000 - 3000 - 1500)
	row := d.bankRow("2026-11-05", net)

	got, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.NotNil(t, got.Booking)
	assert.Equal(t, bankingapp.PayoutBooking{FeesBooked: 1, RowsMatched: 1, LinesLinked: 2, RowsAdded: 1}, *got.Booking)

	p := d.payouts.all[got.Payouts[0].ID]
	assert.Equal(t, row, *p.BankTransactionID)
	require.NotNil(t, p.FeeTransactionID)
	fee := d.repo.txs[*p.FeeTransactionID]
	assert.Equal(t, int64(-1665), fee.AmountMinor, "the fees kept, as one row")
	assert.Equal(t, fee.AmountMinor, fee.LinkedMinor, "booked on the payment fees account")
	assert.Equal(t, net, d.repo.txs[row].LinkedMinor, "the net matched as a transfer from the provider")
	require.NotNil(t, p.Lines[2].TransactionID, "the chargeback is a row to match")
	assert.Equal(t, int64(-3000), d.repo.txs[*p.Lines[2].TransactionID].AmountMinor)
	assert.Zero(t, d.repo.txs[*p.Lines[2].TransactionID].LinkedMinor)
	assert.Contains(t, d.outbox.Subjects(), "bank.provider_payout.booked")

	d.outbox.Events = nil
	again, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	assert.Equal(t, bankingapp.PayoutBooking{}, *again.Booking, "nothing booked twice")
	assert.NotContains(t, d.outbox.Subjects(), "bank.provider_payout.booked")
}

func TestImportPayouts_BooksAKnownPayoutWhenItsBankRowArrives(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	first, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	assert.Zero(t, first.Booking.RowsMatched, "no bank row yet")

	row := d.bankRow("2026-11-06", 10000-165-2000-3000-1500)
	d.outbox.Events = nil
	again, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	assert.Equal(t, 1, again.Booking.RowsMatched)
	assert.Zero(t, again.Booking.FeesBooked, "fees were booked on the first reading")
	assert.Equal(t, row, *d.payouts.all[first.Payouts[0].ID].BankTransactionID)
	var booked []map[string][2]any
	for _, e := range d.outbox.Events {
		if e.Subject == "bank.provider_payout.booked" {
			booked = append(booked, e.Changes())
		}
	}
	require.Len(t, booked, 1)
	assert.Equal(t, [2]any{nil, row}, booked[0]["bank_transaction_id"], "before -> after")
}

func TestImportPayouts_LockedPayoutIsKeptNotBooked(t *testing.T) {
	closed := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	svc, d := setupBooking(t, fixedLock{lock: periods.Lock{YearsTo: &closed}})
	d.bankRow("2026-11-05", 10000-165-2000-3000-1500)

	got, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Added)
	assert.Equal(t, []string{"po_U1"}, got.Booking.Locked)
	assert.Zero(t, got.Booking.FeesBooked)
	assert.Zero(t, got.Booking.RowsMatched)
	assert.Zero(t, got.Booking.RowsAdded)
	for _, tx := range d.repo.txs {
		assert.NotEqual(t, d.stripe.ID, tx.AccountID, "no row on the provider account")
	}
}

func TestImportPayouts_BookingRefusals(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	d.match.feeAccount = ""
	_, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	assert.ErrorIs(t, err, banking.ErrPayoutFeeAccount, "fees need the payment fees account")

	boom := errors.New("boom")
	svc, d = setupBooking(t, fixedLock{err: boom})
	_, err = svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	assert.ErrorIs(t, err, boom)
}

// bookingNet is the net of bookingReport's payout.
const bookingNet = int64(10000 - 165 - 2000 - 3000 - 1500)

// statement imports a CSV statement of the bank account with rows of
// day,amount (in cents).
func (d bookingDeps) statement(t *testing.T, svc *bankingapp.Service, rows ...string) banking.Import {
	t.Helper()
	require.NoError(t, svc.SaveMapping(shopCtx(), d.bank.ID, csvMapping()))
	csv := "Date,Amount,Name,Description\n"
	for _, r := range rows {
		csv += r + ",STRIPE,STRIPE PAYOUT\n"
	}
	imps, err := svc.Import(shopCtx(), bankingapp.Upload{Name: "s.csv", Data: []byte(csv)}, d.bank.ID)
	require.NoError(t, err)
	require.Len(t, imps, 1)
	return imps[0]
}

func (d bookingDeps) rowOn(on string, amount int64) *banking.Transaction {
	for _, t := range d.repo.txs {
		if t.AccountID == d.bank.ID && t.BookingDate.Format(time.DateOnly) == on && t.AmountMinor == amount {
			return &t
		}
	}
	return nil
}

func TestImport_StatementAfterPayoutReportMatchesThePayout(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.Zero(t, report.Booking.RowsMatched, "no bank row yet")
	po := report.Payouts[0].ID

	d.outbox.Events = nil
	d.booking.unmatchedCalls = 0
	d.statement(t, svc, "2026-11-06,33.35", "2026-11-06,-4.50", "2026-11-07,12.00")
	assert.Equal(t, 1, d.booking.unmatchedCalls, "one read of the payouts per import")
	row := d.rowOn("2026-11-06", bookingNet)
	require.NotNil(t, row)
	require.NotNil(t, d.payouts.all[po].BankTransactionID)
	assert.Equal(t, row.ID, *d.payouts.all[po].BankTransactionID)
	assert.Equal(t, bookingNet, row.LinkedMinor, "the net matched as a transfer from the provider")
	var booked []map[string][2]any
	for _, e := range d.outbox.Events {
		if e.Subject == "bank.provider_payout.booked" {
			booked = append(booked, e.Changes())
		}
	}
	require.Len(t, booked, 1)
	assert.Equal(t, [2]any{nil, row.ID}, booked[0]["bank_transaction_id"], "before -> after")

	// The same statement again adds nothing and books nothing.
	d.outbox.Events = nil
	again := d.statement(t, svc, "2026-11-06,33.35", "2026-11-06,-4.50", "2026-11-07,12.00")
	assert.Zero(t, again.Added)
	assert.NotContains(t, d.outbox.Subjects(), "bank.provider_payout.booked")
}

func TestCreateTransaction_ManualRowMatchesThePayout(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	tx, err := svc.CreateTransaction(shopCtx(), d.bank.ID, banking.TransactionInput{BookingDate: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC),
		AmountMinor: bookingNet, Description: "payout"})
	require.NoError(t, err)
	assert.Equal(t, tx.ID, *d.payouts.all[report.Payouts[0].ID].BankTransactionID)
}

func TestImport_StatementWithTwoRowsOfThePayoutsAmountLeavesItUnmatched(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)

	d.outbox.Events = nil
	d.statement(t, svc, "2026-11-05,33.35", "2026-11-06,33.35")
	assert.Nil(t, d.payouts.all[report.Payouts[0].ID].BankTransactionID, "never guess")
	for _, tx := range d.repo.txs {
		if tx.AccountID == d.bank.ID {
			assert.Zero(t, tx.LinkedMinor)
		}
	}
	assert.NotContains(t, d.outbox.Subjects(), "bank.provider_payout.booked")
}

func TestImport_StatementLeavesAMatchedPayoutAlone(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	first := d.bankRow("2026-11-05", bookingNet)
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.Equal(t, 1, report.Booking.RowsMatched)

	d.outbox.Events = nil
	d.statement(t, svc, "2026-11-06,33.35")
	assert.Equal(t, first, *d.payouts.all[report.Payouts[0].ID].BankTransactionID, "the payout keeps its row")
	assert.Zero(t, d.rowOn("2026-11-06", bookingNet).LinkedMinor, "the new row is left for the shop")
	assert.NotContains(t, d.outbox.Subjects(), "bank.provider_payout.booked")
}

func TestImport_StatementRowInALockedPeriodIsNotMatched(t *testing.T) {
	filed := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	svc, d := setupBooking(t, fixedLock{lock: periods.Lock{VATTo: &filed}})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.Empty(t, report.Booking.Locked, "the payout itself is open")

	d.outbox.Events = nil
	d.statement(t, svc, "2026-11-03,33.35")
	assert.Nil(t, d.payouts.all[report.Payouts[0].ID].BankTransactionID)
	assert.Zero(t, d.rowOn("2026-11-03", bookingNet).LinkedMinor)
	assert.NotContains(t, d.outbox.Subjects(), "bank.provider_payout.booked")
}

func TestImport_StatementLeavesALockedPayoutAlone(t *testing.T) {
	closed := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	svc, d := setupBooking(t, fixedLock{lock: periods.Lock{YearsTo: &closed}})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.Equal(t, []string{"po_U1"}, report.Booking.Locked)

	d.outbox.Events = nil
	d.statement(t, svc, "2026-11-05,33.35")
	assert.Nil(t, d.payouts.all[report.Payouts[0].ID].BankTransactionID)
	assert.NotContains(t, d.outbox.Subjects(), "bank.provider_payout.booked")
}

func TestImportPayouts_TwoBankRowsOfTheNetLeaveThePayoutUnmatched(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	d.bankRow("2026-11-05", bookingNet)
	d.bankRow("2026-11-06", bookingNet)

	got, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	assert.Zero(t, got.Booking.RowsMatched, "never guess, not even the closest row")
	assert.Nil(t, d.payouts.all[got.Payouts[0].ID].BankTransactionID)
	assert.Equal(t, 1, got.Booking.FeesBooked, "the rest is booked")
}

func TestImportPayouts_ARowThatFitsAnEarlierPayoutTooIsNotMatched(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	_, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	row := d.bankRow("2026-11-06", bookingNet)

	// A second payout of the same net two days later: the row fits both.
	later := strings.ReplaceAll(strings.ReplaceAll(bookingReport, "po_U1", "po_U2"), "2026-11-04 00:00:00", "2026-11-06 00:00:00")
	later = strings.ReplaceAll(later, "txn_", "txn_b")
	got, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(later)})
	require.NoError(t, err)
	assert.Zero(t, got.Booking.RowsMatched)
	assert.Zero(t, d.repo.txs[row].LinkedMinor)
}

// A report holding payouts in two currencies reads those in the
// account's and names the others (#180).
func TestImportPayouts_PayoutsInAnotherCurrencyAreSkippedAndNamed(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	report := bookingReport + "po_USD,2026-11-04 00:00:00,txn_u,2026-11-01 10:00:00,usd,40.00,1.00,charge,Order 9,pi_9\n"
	got, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(report)})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Added)
	assert.Equal(t, []banking.SkippedPayout{{ExternalID: "po_USD", Currency: "USD", Reason: banking.SkipOtherCurrency}}, got.Skipped)
	assert.Len(t, d.payouts.all, 1)
}

// feesBooked is the amount booked on the payment fees account.
func (d bookingDeps) feesBooked() int64 {
	var sum int64
	for _, a := range d.match.allocs {
		if a.LedgerAccountID != nil && *a.LedgerAccountID == d.match.feeAccount {
			sum += a.AmountMinor
		}
	}
	return sum
}

// providerBalance is the sum of the rows on the provider account and of
// the transfers matched to it from other accounts.
func (d bookingDeps) providerBalance() int64 {
	var sum int64
	for _, t := range d.repo.txs {
		if t.AccountID == d.stripe.ID {
			sum += t.AmountMinor
		}
	}
	for _, a := range d.match.allocs {
		if a.CounterAccountID != nil && *a.CounterAccountID == d.stripe.ID {
			sum -= a.AmountMinor
		}
	}
	return sum
}

// #172: the bank row of a payout booked from its report, booked by hand
// afterwards, is linked to that payout and its fee is not booked again.
func TestBookPayout_PayoutBookedFromItsReportIsLinkedNotBookedAgain(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.Equal(t, 1, report.Booking.FeesBooked)
	po := report.Payouts[0].ID
	feeBefore := *d.payouts.all[po].FeeTransactionID
	row := d.bankRow("2026-11-05", bookingNet) // not seen by the arrival matcher
	balance := d.providerBalance()

	d.outbox.Events = nil
	fee := int64(500)
	r, err := svc.BookPayout(shopCtx(), row, bankingapp.PayoutInput{ProviderAccountID: d.stripe.ID, FeeMinor: &fee})
	require.NoError(t, err)

	assert.Equal(t, int64(-1665), d.feesBooked(), "the report's fee, once")
	assert.Nil(t, feeTxOf(matchDeps{deps: d.deps, match: d.match}, row), "no fee row of the hand booking")
	p := d.payouts.all[po]
	require.NotNil(t, p.BankTransactionID)
	assert.Equal(t, row, *p.BankTransactionID, "the row is the payout's")
	assert.Equal(t, feeBefore, *p.FeeTransactionID)
	assert.Equal(t, bookingNet, d.repo.txs[row].LinkedMinor, "the net moves from the provider account")
	assert.Equal(t, balance-bookingNet, d.providerBalance(), "the provider account pays out the net only")
	assert.Equal(t, banking.PayoutSplit{GrossMinor: bookingNet + 1665, FeeMinor: 1665, NetMinor: bookingNet, Detail: banking.FeeReport}, r.Split)
	assert.Contains(t, d.outbox.Subjects(), "bank.provider_payout.booked")
	assert.NotContains(t, d.outbox.Subjects(), "bank.payout.booked")
}

// #172, the other order: a payout booked by hand, then its report read,
// keeps the hand-booked fee row and books no second fee.
func TestImportPayouts_PayoutBookedByHandFirstBooksNoSecondFee(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	row := d.bankRow("2026-11-05", bookingNet)
	fee := int64(1665)
	_, err := svc.BookPayout(shopCtx(), row, bankingapp.PayoutInput{ProviderAccountID: d.stripe.ID, FeeMinor: &fee})
	require.NoError(t, err)
	handFee := feeTxOf(matchDeps{deps: d.deps, match: d.match}, row)
	require.NotNil(t, handFee)

	got, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Booking.RowsAdopted)
	assert.Zero(t, got.Booking.FeesBooked)
	p := d.payouts.all[got.Payouts[0].ID]
	assert.Equal(t, row, *p.BankTransactionID)
	assert.Equal(t, handFee.ID, *p.FeeTransactionID, "the hand-booked fee row is the payout's")
	assert.Equal(t, int64(-1665), d.feesBooked(), "the fee, once")
}

func TestBookPayout_TwoReportPayoutsFitTheRowRefuses(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	_, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	later := strings.ReplaceAll(strings.ReplaceAll(bookingReport, "po_U1", "po_U2"), "2026-11-04 00:00:00", "2026-11-06 00:00:00")
	later = strings.ReplaceAll(later, "txn_", "txn_b")
	_, err = svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(later)})
	require.NoError(t, err)
	row := d.bankRow("2026-11-06", bookingNet)
	fees := d.feesBooked()

	_, err = svc.BookPayout(shopCtx(), row, bankingapp.PayoutInput{ProviderAccountID: d.stripe.ID})
	require.ErrorIs(t, err, banking.ErrPayoutAmbiguous)
	assert.Contains(t, err.Error(), "po_U1")
	assert.Contains(t, err.Error(), "po_U2")
	assert.Zero(t, d.repo.txs[row].LinkedMinor, "never guess")
	assert.Equal(t, fees, d.feesBooked())
}

func TestBookPayout_NoReportPayoutBooksAsBefore(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	row := d.bankRow("2026-11-05", bookingNet)
	fee := int64(400)
	r, err := svc.BookPayout(shopCtx(), row, bankingapp.PayoutInput{ProviderAccountID: d.stripe.ID, FeeMinor: &fee})
	require.NoError(t, err)
	assert.Equal(t, banking.FeeTyped, r.Split.Detail)
	assert.Equal(t, int64(-400), d.feesBooked())
	assert.NotNil(t, feeTxOf(matchDeps{deps: d.deps, match: d.match}, row))
}

// #209: the payout's fee was booked from its report, then its period was
// locked; its bank row arrives after the lock. "Book payout" links the
// row to the payout and moves the net, on the row's open date; the fee
// is not booked again.
func TestBookPayout_LockedReportPayoutIsLinkedNotBookedAgain(t *testing.T) {
	svc, d := setupBooking(t, fixedLock{})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.Equal(t, 1, report.Booking.FeesBooked)
	po := report.Payouts[0].ID
	feeBefore := *d.payouts.all[po].FeeTransactionID
	filed := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC) // the payout's day
	svc = svc.WithPayoutBooking(d.booking, fixedLock{lock: periods.Lock{VATTo: &filed}})
	row := d.bankRow("2026-11-05", bookingNet)
	balance := d.providerBalance()
	before := map[string]bool{}
	for id := range d.match.allocs {
		before[id] = true
	}

	fee := int64(500)
	r, err := svc.BookPayout(shopCtx(), row, bankingapp.PayoutInput{ProviderAccountID: d.stripe.ID, FeeMinor: &fee})
	require.NoError(t, err)

	assert.Equal(t, int64(-1665), d.feesBooked(), "the report's fee, once")
	assert.Nil(t, feeTxOf(matchDeps{deps: d.deps, match: d.match}, row), "no fee row of the hand booking")
	p := d.payouts.all[po]
	require.NotNil(t, p.BankTransactionID)
	assert.Equal(t, row, *p.BankTransactionID)
	assert.Equal(t, feeBefore, *p.FeeTransactionID)
	assert.Equal(t, balance-bookingNet, d.providerBalance(), "the provider account pays out the net only")
	assert.Equal(t, banking.FeeReport, r.Split.Detail)
	require.Len(t, d.match.allocs, len(before)+1, "only the net is booked")
	for id, a := range d.match.allocs {
		if !before[id] {
			assert.Equal(t, row, a.TransactionID, "booked on the bank row, on its open date")
		}
	}
}

// #209: a payout read from its report while its period was locked has no
// fee booked: "Book payout" books it as before, the fee once.
func TestBookPayout_LockedReportPayoutWithoutItsFeeBooksAsBefore(t *testing.T) {
	filed := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	svc, d := setupBooking(t, fixedLock{lock: periods.Lock{VATTo: &filed}})
	report, err := svc.ImportPayouts(shopCtx(), d.stripe.ID, bankingapp.Upload{Data: []byte(bookingReport)})
	require.NoError(t, err)
	require.Equal(t, []string{"po_U1"}, report.Booking.Locked)
	row := d.bankRow("2026-11-05", bookingNet)

	fee := int64(400)
	r, err := svc.BookPayout(shopCtx(), row, bankingapp.PayoutInput{ProviderAccountID: d.stripe.ID, FeeMinor: &fee})
	require.NoError(t, err)
	assert.Equal(t, banking.FeeTyped, r.Split.Detail)
	assert.Equal(t, int64(-400), d.feesBooked(), "the fee, once")
}
