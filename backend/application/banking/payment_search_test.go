package banking_test

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// memFinder searches the memRepo's transactions as the database does.
type memFinder struct{ repo *memRepo }

func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (f memFinder) found(t banking.Transaction) banking.FoundTransaction {
	return banking.FoundTransaction{Transaction: t, AccountName: f.repo.accounts[t.AccountID].Name}
}

func (f memFinder) sorted(list []banking.FoundTransaction) []banking.FoundTransaction {
	sort.Slice(list, func(i, j int) bool { return list[i].BookingDate.After(list[j].BookingDate) })
	return list
}

func (f memFinder) way(t banking.Transaction, currency string, in bool) bool {
	return f.repo.accounts[t.AccountID].Currency == currency && (t.AmountMinor > 0) == in
}

func (f memFinder) FindTransactions(_ context.Context, pf banking.PaymentFilter) ([]banking.FoundTransaction, int, error) {
	var out []banking.FoundTransaction
	for _, t := range f.repo.txs {
		amount := t.AmountMinor
		if amount < 0 {
			amount = -amount
		}
		switch {
		case !f.way(t, pf.Currency, pf.MoneyIn),
			pf.AmountMin != nil && amount < *pf.AmountMin, pf.AmountMax != nil && amount > *pf.AmountMax,
			pf.From != nil && t.BookingDate.Before(*pf.From), pf.To != nil && t.BookingDate.After(*pf.To),
			pf.Text != "" && !strings.Contains(squash(t.CounterpartyName+t.CounterpartyIBAN+t.Description+t.BankReference), squash(pf.Text)):
			continue
		}
		out = append(out, f.found(t))
	}
	return f.sorted(out), len(out), nil
}

func (f memFinder) PaymentLeads(_ context.Context, lf banking.LeadFilter) ([]banking.FoundTransaction, error) {
	var out []banking.FoundTransaction
	for _, t := range f.repo.txs {
		if !f.way(t, lf.Currency, lf.MoneyIn) || t.OpenMinor() == 0 {
			continue
		}
		text := squash(t.Description + t.BankReference)
		lead := t.AmountMinor == lf.AmountMinor || (lf.IBAN != "" && t.CounterpartyIBAN == lf.IBAN)
		for _, m := range lf.Mentions {
			lead = lead || strings.Contains(text, m)
		}
		if lead {
			out = append(out, f.found(t))
		}
	}
	return f.sorted(out), nil
}

// fixedLocks locks the books up to a day.
type fixedLocks struct{ to *time.Time }

func (l fixedLocks) Lock(context.Context) (periods.Lock, error) {
	return periods.Lock{YearsTo: l.to}, nil
}

func setupSearch(t *testing.T) (*bankingapp.Service, matchDeps, string) {
	svc, d := setupMatch(t)
	svc.WithPaymentSearch(memFinder{d.repo})
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	return svc, d, a.ID
}

// unpaidInvoice is an issued invoice of 42.10 to Example Buyer, issued
// ten days ago, due in twenty.
func (d matchDeps) unpaidInvoice(id, number string) *invoices.Invoice {
	issued, due := now.AddDate(0, 0, -10), now.AddDate(0, 0, 20)
	inv := &invoices.Invoice{ID: id, Number: number, Status: invoices.Issued, Currency: "EUR", IssueDate: &issued, DueDate: &due,
		BillTo: invoices.BillTo{Name: "Example Buyer"},
		Lines:  []invoices.Line{{Description: "Tea", QuantityMilli: 1000, UnitPriceMinor: 4210}}}
	d.inv.byID[id] = inv
	return inv
}

func txOn(t *testing.T, svc *bankingapp.Service, accountID string, on time.Time, amount int64, name, desc string) *banking.Transaction {
	t.Helper()
	tx, err := svc.CreateTransaction(shopCtx(), accountID, banking.TransactionInput{BookingDate: on, AmountMinor: amount,
		CounterpartyName: name, Description: desc})
	require.NoError(t, err)
	return tx
}

func str(s string) *string { return &s }

func foundIDs(list []banking.FoundTransaction) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = x.ID
	}
	return out
}

func TestSearchPayments_TheCustomersPaymentComesFirstAndBest(t *testing.T) {
	svc, d, acc := setupSearch(t)
	d.unpaidInvoice("inv-1", "2026-0042")
	issued := now.AddDate(0, 0, -10)
	other := txOn(t, svc, acc, issued.AddDate(0, 0, 2), 4210, "Someone Else", "groceries")
	paid := txOn(t, svc, acc, issued.AddDate(0, 0, 3), 4210, "Example Buyer", "thanks")
	txOn(t, svc, acc, issued.AddDate(0, 0, 3), -4210, "Example Buyer", "money out")

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: "inv-1"})

	require.NoError(t, err)
	assert.Equal(t, bankingapp.PaymentTarget{Kind: banking.TargetInvoice, ID: "inv-1", Label: "2026-0042", Currency: "EUR",
		OpenMinor: 4210, MoneyIn: true}, got.Target)
	require.NotEmpty(t, got.Suggestions)
	assert.Equal(t, paid.ID, got.Suggestions[0].ID)
	assert.True(t, got.Suggestions[0].Best)
	assert.Equal(t, "Main", got.Suggestions[0].AccountName)
	assert.ElementsMatch(t, []string{paid.ID, other.ID}, foundIDs(got.Results), "money in only")
	assert.Equal(t, 2, got.Total)
}

// Any transaction, however old, is found by its text.
func TestSearchPayments_FreeSearchFindsAnOldTransaction(t *testing.T) {
	svc, d, acc := setupSearch(t)
	d.unpaidInvoice("inv-1", "2026-0042")
	old := txOn(t, svc, acc, time.Date(2019, 5, 2, 0, 0, 0, 0, time.UTC), 1500, "Shop", "Deposit for the market stall")
	txOn(t, svc, acc, now, 1500, "Shop", "Something else")

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: "inv-1", Text: "market-stall"})

	require.NoError(t, err)
	assert.Equal(t, []string{old.ID}, foundIDs(got.Results))
	assert.Empty(t, got.Suggestions)
}

// A transaction matched in full elsewhere is listed with nothing left,
// and linking it is refused.
func TestSearchPayments_FullyMatchedElsewhereIsNotAvailable(t *testing.T) {
	svc, d, acc := setupSearch(t)
	d.unpaidInvoice("inv-1", "2026-0042")
	d.unpaidInvoice("inv-2", "2026-0043")
	tx := txOn(t, svc, acc, now, 4210, "Example Buyer", "2026-0043")
	_, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-2"})
	require.NoError(t, err)

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: "inv-1"})
	require.NoError(t, err)
	assert.Empty(t, got.Suggestions, "nothing left of it to suggest")
	require.Len(t, got.Results, 1)
	assert.Equal(t, int64(0), got.Results[0].OpenMinor())

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1"})
	assert.ErrorIs(t, err, banking.ErrLinkTooMuch)
	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1", AmountMinor: 4210})
	assert.ErrorIs(t, err, banking.ErrLinkTooMuch)
}

// Linking from the invoice is the bank side's match: the same use case,
// payment and events.
func TestSearchPayments_LinkingFromTheInvoiceIsTheBankSidesMatch(t *testing.T) {
	svc, d, acc := setupSearch(t)
	d.unpaidInvoice("inv-1", "2026-0042")
	tx := txOn(t, svc, acc, now, 5000, "Example Buyer", "two things")

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: "inv-1"})
	require.NoError(t, err)
	before := len(d.outbox.Subjects())
	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1", AmountMinor: min(got.Target.OpenMinor, got.Results[0].OpenMinor())})

	require.NoError(t, err)
	assert.Equal(t, banking.Partly, m.Transaction.State())
	require.Len(t, m.Payments, 1)
	assert.Equal(t, int64(4210), m.Payments[0].AmountMinor)
	assert.Equal(t, banking.ViaManual, m.Payments[0].Via)
	assert.Equal(t, []string{"add inv-1"}, d.inv.useCase)
	assert.Equal(t, []string{"bank.transaction.matched"}, d.outbox.Subjects()[before:])
	assert.Equal(t, invoices.StatePaid, d.inv.byID["inv-1"].Settlement(now).State)
}

// A payment typed in by hand that waits for its bank transaction is
// linked, not paid twice: the invoice keeps one payment.
func TestSearchPayments_AWaitingPaymentIsLinkedNotAddedTwice(t *testing.T) {
	svc, d, acc := setupSearch(t)
	inv := d.unpaidInvoice("inv-1", "2026-0042")
	inv.Payments = []invoices.Payment{{ID: "p-typed", InvoiceID: "inv-1", PaidOn: now.AddDate(0, 0, -30), AmountMinor: 4210}}
	tx := txOn(t, svc, acc, now, 4210, "Example Buyer", "payment")

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: "inv-1"})
	require.NoError(t, err)
	assert.Equal(t, int64(0), got.Target.OpenMinor, "paid, by hand")
	assert.True(t, got.Target.MoneyIn)
	assert.Equal(t, []bankingapp.WaitingPayment{{ID: "p-typed", PaidOn: now.AddDate(0, 0, -30), AmountMinor: 4210}}, got.Target.Waiting)
	require.NotEmpty(t, got.Suggestions)
	assert.Equal(t, tx.ID, got.Suggestions[0].ID)

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1", PaymentID: "p-typed"})

	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	require.Len(t, d.inv.byID["inv-1"].Payments, 1, "one payment, not two")
	assert.Equal(t, tx.ID, *d.inv.byID["inv-1"].Payments[0].BankTransactionID)
	assert.Equal(t, []string{"book inv-1 p-typed"}, d.inv.useCase)
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.matched")

	_, err = svc.Link(shopCtx(), txOn(t, svc, acc, now, 4210, "x", "y").ID, bankingapp.LinkInput{InvoiceID: "inv-1", PaymentID: "p-typed"})
	assert.ErrorIs(t, err, invoices.ErrPaymentBooked, "linked once")
	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1", PaymentID: "nope"})
	assert.Error(t, err)
}

func TestSearchPayments_IncomingDocumentGoesByMoneyOut(t *testing.T) {
	svc, d, acc := setupSearch(t)
	d.bookedBill("doc-1", "INV-55821")
	paid := txOn(t, svc, acc, now, -6050, "Example Cloud", "invoice INV-55821")
	txOn(t, svc, acc, now, 6050, "Example Cloud", "INV-55821 money in")
	used := txOn(t, svc, acc, now, -6050, "Example Cloud", "other bill")
	d.bookedBill("doc-2", "OTHER-1")
	_, err := svc.Link(shopCtx(), used.ID, bankingapp.LinkInput{IncomingID: "doc-2"})
	require.NoError(t, err)

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{IncomingID: "doc-1"})

	require.NoError(t, err)
	assert.False(t, got.Target.MoneyIn)
	assert.Equal(t, "INV-55821", got.Target.Label)
	require.NotEmpty(t, got.Suggestions)
	assert.Equal(t, paid.ID, got.Suggestions[0].ID)
	assert.True(t, got.Suggestions[0].Best)
	assert.ElementsMatch(t, []string{paid.ID, used.ID}, foundIDs(got.Results), "money out only")

	_, err = svc.Link(shopCtx(), used.ID, bankingapp.LinkInput{IncomingID: "doc-1"})
	assert.ErrorIs(t, err, banking.ErrLinkTooMuch)
	m, err := svc.Link(shopCtx(), paid.ID, bankingapp.LinkInput{IncomingID: "doc-1"})
	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	assert.Equal(t, incoming.StatePaid, d.inc.byID["doc-1"].Settlement(now).State)
}

func TestSearchPayments_IncomingWaitingPayment(t *testing.T) {
	svc, d, acc := setupSearch(t)
	doc := d.bookedBill("doc-1", "INV-55821")
	doc.Payments = []incoming.Payment{{ID: "dp-typed", DocumentID: "doc-1", PaidOn: now.AddDate(0, -2, 0), AmountMinor: 6050}}
	tx := txOn(t, svc, acc, now, -6050, "Example Cloud", "hosting")

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{IncomingID: "doc-1"})
	require.NoError(t, err)
	assert.False(t, got.Target.MoneyIn)
	require.Len(t, got.Target.Waiting, 1)

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1", PaymentID: "dp-typed"})
	require.NoError(t, err)
	require.Len(t, d.inc.byID["doc-1"].Payments, 1)
	assert.Equal(t, []string{"book doc-1 dp-typed"}, d.inc.useCase)
}

// A refund: an invoice credited for more than was paid offers money out.
func TestSearchPayments_RefundOffersMoneyOut(t *testing.T) {
	svc, d, acc := setupSearch(t)
	inv := d.unpaidInvoice("inv-1", "2026-0042")
	inv.Payments = []invoices.Payment{{ID: "p1", InvoiceID: "inv-1", PaidOn: now, AmountMinor: 5000, BankTransactionID: str("elsewhere"), BankLink: "manual"}}
	out := txOn(t, svc, acc, now, -790, "Example Buyer", "refund 2026-0042")
	txOn(t, svc, acc, now, 790, "Example Buyer", "in")

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: "inv-1"})

	require.NoError(t, err)
	assert.False(t, got.Target.MoneyIn)
	assert.Equal(t, int64(790), got.Target.OpenMinor)
	assert.Empty(t, got.Target.Waiting, "a payment matched already does not wait")
	assert.Equal(t, []string{out.ID}, foundIDs(got.Results))
}

func TestSearchPayments_NotForAPaidDraftOrCreditNote(t *testing.T) {
	svc, d, _ := setupSearch(t)
	paid := d.unpaidInvoice("inv-paid", "2026-0001")
	paid.Payments = []invoices.Payment{{ID: "p1", InvoiceID: "inv-paid", PaidOn: now, AmountMinor: 4210, BankTransactionID: str("x"), BankLink: "manual"}}
	d.unpaidInvoice("inv-draft", "").Status = invoices.Draft
	credit := d.unpaidInvoice("inv-cn", "2026-0003")
	credit.CreditsInvoiceID = str("inv-paid")

	for _, id := range []string{"inv-paid", "inv-draft", "inv-cn"} {
		_, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: id})
		assert.ErrorIs(t, err, banking.ErrTargetNotOpen, id)
	}
	_, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{})
	assert.ErrorIs(t, err, banking.ErrSearchTarget)
}

// A transaction dated in a closed year or filed VAT period is refused,
// from either side.
func TestLink_RefusedInALockedPeriod(t *testing.T) {
	svc, d, acc := setupSearch(t)
	lockedTo := now.AddDate(0, 0, -5)
	svc.WithPeriodLocks(fixedLocks{to: &lockedTo})
	d.unpaidInvoice("inv-1", "2026-0042")
	d.bookedBill("doc-1", "INV-1")
	in := txOn(t, svc, acc, now.AddDate(0, 0, -6), 4210, "Example Buyer", "old")
	out := txOn(t, svc, acc, now.AddDate(0, 0, -6), -6050, "Example Cloud", "old")

	_, err := svc.Link(shopCtx(), in.ID, bankingapp.LinkInput{InvoiceID: "inv-1"})
	assert.ErrorIs(t, err, periods.ErrLocked)
	_, err = svc.Link(shopCtx(), out.ID, bankingapp.LinkInput{IncomingID: "doc-1"})
	assert.ErrorIs(t, err, periods.ErrLocked)
	assert.Empty(t, d.inv.byID["inv-1"].Payments)

	open := txOn(t, svc, acc, now, 4210, "Example Buyer", "new")
	_, err = svc.Link(shopCtx(), open.ID, bankingapp.LinkInput{InvoiceID: "inv-1"})
	assert.NoError(t, err)
}
