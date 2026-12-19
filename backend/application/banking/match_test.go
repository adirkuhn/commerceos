package banking_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// memMatch keeps matches in memory and keeps the memRepo's transactions'
// matched amounts in step, as the database works them out.
type memMatch struct {
	repo     *memRepo
	allocs   map[string]banking.Allocation
	rules    map[string]banking.Rule
	payments map[string]banking.LinkedPayment // by payment id
	payTx    map[string]string                // payment id -> transaction
	ibans    map[string]string
	orders   []banking.ProviderOrder
	// feeAccount is the payment fees role's account, "" for none.
	feeAccount string
}

func (m *memMatch) bump(txID string, by int64) {
	t := m.repo.txs[txID]
	t.LinkedMinor += by
	m.repo.txs[txID] = t
}

func (m *memMatch) LockTransaction(ctx context.Context, id string) (*banking.Transaction, error) {
	return m.repo.GetTransaction(ctx, id)
}

func (m *memMatch) TransactionsByIDs(_ context.Context, ids []string) ([]banking.Transaction, error) {
	var out []banking.Transaction
	for _, id := range ids {
		out = append(out, m.repo.txs[id])
	}
	return out, nil
}

func (m *memMatch) Allocations(_ context.Context, txID string) ([]banking.Allocation, error) {
	var out []banking.Allocation
	for _, a := range m.allocs {
		if a.TransactionID == txID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *memMatch) AddAllocation(_ context.Context, a *banking.Allocation) error {
	a.ID = m.repo.next("alloc")
	m.allocs[a.ID] = *a
	m.bump(a.TransactionID, a.AmountMinor)
	return nil
}

func (m *memMatch) DeleteAllocation(_ context.Context, txID, id string) error {
	a, ok := m.allocs[id]
	if !ok || a.TransactionID != txID {
		return banking.ErrLinkNotFound
	}
	delete(m.allocs, id)
	m.bump(txID, -a.AmountMinor)
	return nil
}

func (m *memMatch) Payments(_ context.Context, txID string) ([]banking.LinkedPayment, error) {
	var out []banking.LinkedPayment
	for id, p := range m.payments {
		if m.payTx[id] == txID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memMatch) PaidLinks(context.Context, []string) ([]banking.PaidLink, error) { return nil, nil }

func (m *memMatch) CustomerIBANs(context.Context, []string) (map[string]string, error) {
	return m.ibans, nil
}

func (m *memMatch) SupplierIBANs(context.Context, []string) (map[string]string, error) {
	return m.ibans, nil
}

func (m *memMatch) CategoriesUsed(context.Context, string, string, int) ([]banking.CategoryUse, error) {
	return []banking.CategoryUse{{LedgerAccountID: "cost-1", Times: 3}}, nil
}

func (m *memMatch) ListRules(context.Context) ([]banking.Rule, error) {
	var out []banking.Rule
	for _, r := range m.rules {
		out = append(out, r)
	}
	return out, nil
}

func (m *memMatch) GetRule(_ context.Context, id string) (*banking.Rule, error) {
	r, ok := m.rules[id]
	if !ok {
		return nil, banking.ErrRuleNotFound
	}
	return &r, nil
}

func (m *memMatch) CreateRule(_ context.Context, r *banking.Rule) error {
	r.ID = m.repo.next("rule")
	m.rules[r.ID] = *r
	return nil
}

func (m *memMatch) UpdateRule(_ context.Context, r *banking.Rule) error {
	m.rules[r.ID] = *r
	return nil
}

func (m *memMatch) DeleteRule(_ context.Context, id string) error {
	delete(m.rules, id)
	return nil
}

func (m *memMatch) ProviderOrders(context.Context, banking.Account, *time.Time, time.Time) ([]banking.ProviderOrder, error) {
	return m.orders, nil
}

func (m *memMatch) LastPayoutBefore(context.Context, string, string, time.Time) (*time.Time, error) {
	return nil, nil
}

func (m *memMatch) PaymentFeesAccount(context.Context) (string, error) { return m.feeAccount, nil }

func (m *memMatch) PayoutFee(_ context.Context, payoutID string) (*banking.Transaction, error) {
	for _, t := range m.repo.txs {
		if t.PayoutOf != nil && *t.PayoutOf == payoutID {
			return &t, nil
		}
	}
	return nil, nil
}

// memInvoices holds sales invoices; its *InTx methods stand in for the
// invoices use case and note each call.
type memInvoices struct {
	m       *memMatch
	byID    map[string]*invoices.Invoice
	useCase []string
}

func (f *memInvoices) AddPaymentInTx(ctx context.Context, p *invoices.Payment) error {
	f.useCase = append(f.useCase, "add "+p.InvoiceID)
	return f.AddPayment(ctx, p)
}

func (f *memInvoices) DeletePaymentInTx(ctx context.Context, invoiceID, paymentID string) error {
	f.useCase = append(f.useCase, "delete "+invoiceID+" "+paymentID)
	return f.DeletePayment(ctx, invoiceID, paymentID)
}

func (f *memInvoices) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	inv, ok := f.byID[id]
	if !ok {
		return nil, invoices.ErrNotFound
	}
	c := *inv
	return &c, nil
}

func (f *memInvoices) List(context.Context, invoices.Filter) ([]invoices.Invoice, error) {
	var out []invoices.Invoice
	for _, inv := range f.byID {
		out = append(out, *inv)
	}
	return out, nil
}

func (f *memInvoices) AddPayment(_ context.Context, p *invoices.Payment) error {
	p.ID = f.m.repo.next("pay")
	inv := f.byID[p.InvoiceID]
	inv.Payments = append(inv.Payments, *p)
	if p.BankTransactionID != nil {
		f.m.payments[p.ID] = banking.LinkedPayment{Kind: banking.TargetInvoice, PaymentID: p.ID, TargetID: inv.ID, Label: inv.Number,
			AmountMinor: p.AmountMinor, Via: banking.Via(p.BankLink)}
		f.m.payTx[p.ID] = *p.BankTransactionID
		f.m.bump(*p.BankTransactionID, p.AmountMinor)
	}
	return nil
}

func (f *memInvoices) DeletePayment(_ context.Context, invoiceID, paymentID string) error {
	inv := f.byID[invoiceID]
	for i, p := range inv.Payments {
		if p.ID == paymentID {
			inv.Payments = append(inv.Payments[:i], inv.Payments[i+1:]...)
			if tx, ok := f.m.payTx[paymentID]; ok {
				f.m.bump(tx, -p.AmountMinor)
				delete(f.m.payTx, paymentID)
				delete(f.m.payments, paymentID)
			}
			return nil
		}
	}
	return invoices.ErrPaymentNotFound
}

// BookPaymentInTx stands in for the invoices use case: it notes the call
// and books p in the fake repository; the use case records the event.
func (f *memInvoices) BookPaymentInTx(ctx context.Context, p invoices.Payment) error {
	f.useCase = append(f.useCase, "book "+p.InvoiceID+" "+p.ID)
	return f.BookPayment(ctx, p)
}

func (f *memInvoices) BookPayment(_ context.Context, p invoices.Payment) error {
	inv := f.byID[p.InvoiceID]
	for i, x := range inv.Payments {
		if x.ID == p.ID {
			inv.Payments[i] = p
			if p.BankTransactionID != nil {
				f.m.payments[p.ID] = banking.LinkedPayment{Kind: banking.TargetInvoice, PaymentID: p.ID, TargetID: inv.ID, Label: inv.Number,
					AmountMinor: p.AmountMinor, Via: banking.Via(p.BankLink)}
				f.m.payTx[p.ID] = *p.BankTransactionID
				f.m.bump(*p.BankTransactionID, p.AmountMinor)
			}
			return nil
		}
	}
	return invoices.ErrPaymentNotFound
}

// memIncoming holds incoming documents; its *InTx methods stand in for
// the incoming use case and note each call.
type memIncoming struct {
	m       *memMatch
	byID    map[string]*incoming.Document
	useCase []string
}

func (f *memIncoming) AddPaymentInTx(ctx context.Context, p *incoming.Payment) error {
	f.useCase = append(f.useCase, "add "+p.DocumentID)
	return f.AddPayment(ctx, p)
}

func (f *memIncoming) DeletePaymentInTx(ctx context.Context, documentID, paymentID string) error {
	f.useCase = append(f.useCase, "delete "+documentID+" "+paymentID)
	return f.DeletePayment(ctx, documentID, paymentID)
}

func (f *memIncoming) Get(_ context.Context, id string) (*incoming.Document, error) {
	d, ok := f.byID[id]
	if !ok {
		return nil, incoming.ErrNotFound
	}
	c := *d
	return &c, nil
}

func (f *memIncoming) List(context.Context, incoming.Filter) ([]incoming.Document, error) {
	var out []incoming.Document
	for _, d := range f.byID {
		out = append(out, *d)
	}
	return out, nil
}

func (f *memIncoming) AddPayment(_ context.Context, p *incoming.Payment) error {
	p.ID = f.m.repo.next("dpay")
	d := f.byID[p.DocumentID]
	d.Payments = append(d.Payments, *p)
	if p.BankTransactionID != nil {
		f.m.payments[p.ID] = banking.LinkedPayment{Kind: banking.TargetIncoming, PaymentID: p.ID, TargetID: d.ID, Label: d.Reference,
			AmountMinor: -p.AmountMinor, Via: banking.Via(p.BankLink)}
		f.m.payTx[p.ID] = *p.BankTransactionID
		f.m.bump(*p.BankTransactionID, -p.AmountMinor)
	}
	return nil
}

func (f *memIncoming) DeletePayment(_ context.Context, docID, paymentID string) error {
	d := f.byID[docID]
	for i, p := range d.Payments {
		if p.ID == paymentID {
			d.Payments = append(d.Payments[:i], d.Payments[i+1:]...)
			if tx, ok := f.m.payTx[paymentID]; ok {
				f.m.bump(tx, p.AmountMinor)
				delete(f.m.payTx, paymentID)
				delete(f.m.payments, paymentID)
			}
			return nil
		}
	}
	return incoming.ErrPaymentNotFound
}

// BookPaymentInTx stands in for the incoming use case, as memInvoices'.
func (f *memIncoming) BookPaymentInTx(ctx context.Context, p incoming.Payment) error {
	f.useCase = append(f.useCase, "book "+p.DocumentID+" "+p.ID)
	return f.BookPayment(ctx, p)
}

func (f *memIncoming) BookPayment(_ context.Context, p incoming.Payment) error {
	d := f.byID[p.DocumentID]
	for i, x := range d.Payments {
		if x.ID == p.ID {
			d.Payments[i] = p
			if p.BankTransactionID != nil {
				f.m.payments[p.ID] = banking.LinkedPayment{Kind: banking.TargetIncoming, PaymentID: p.ID, TargetID: d.ID, Label: d.Reference,
					AmountMinor: -p.AmountMinor, Via: banking.Via(p.BankLink)}
				f.m.payTx[p.ID] = *p.BankTransactionID
				f.m.bump(*p.BankTransactionID, -p.AmountMinor)
			}
			return nil
		}
	}
	return incoming.ErrPaymentNotFound
}

type matchDeps struct {
	deps
	match *memMatch
	inv   *memInvoices
	inc   *memIncoming
}

func setupMatch(t *testing.T) (*bankingapp.Service, matchDeps) {
	svc, d := setup(t)
	m := &memMatch{repo: d.repo, allocs: map[string]banking.Allocation{}, rules: map[string]banking.Rule{},
		payments: map[string]banking.LinkedPayment{}, payTx: map[string]string{}, ibans: map[string]string{}}
	inv := &memInvoices{m: m, byID: map[string]*invoices.Invoice{}}
	inc := &memIncoming{m: m, byID: map[string]*incoming.Document{}}
	return svc.WithMatching(m, inv, inv, inc, inc), matchDeps{deps: d, match: m, inv: inv, inc: inc}
}

func vat21() *string { s := "vat-21"; return &s }

// issuedInvoice is an issued invoice of 121.00 (100 + 21% VAT).
func (d matchDeps) issuedInvoice(id, number string) *invoices.Invoice {
	due := now.AddDate(0, 0, 14)
	inv := &invoices.Invoice{ID: id, Number: number, Status: invoices.Issued, Currency: "EUR", DueDate: &due,
		BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
		Lines:  []invoices.Line{{Description: "Coffee", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: vat21(), VATRateBasisPoints: 2100}}}
	d.inv.byID[id] = inv
	return inv
}

// bookedBill is a booked purchase invoice of 60.50 (50 + 21% VAT).
func (d matchDeps) bookedBill(id, reference string) *incoming.Document {
	doc := &incoming.Document{ID: id, Kind: incoming.PurchaseInvoice, Status: incoming.Booked, Currency: "EUR", Reference: reference,
		SupplierName: "Example Cloud Ltd",
		Lines:        []incoming.Line{{Description: "Hosting", QuantityMilli: 1000, UnitPriceMinor: 5000, VATCodeID: vat21(), VATRateBasisPoints: 2100}}}
	d.inc.byID[id] = doc
	return doc
}

func manualTx(t *testing.T, svc *bankingapp.Service, accountID string, amount int64, desc string) *banking.Transaction {
	t.Helper()
	tx, err := svc.CreateTransaction(shopCtx(), accountID, banking.TransactionInput{BookingDate: now, AmountMinor: amount,
		CounterpartyName: "J. Voorbeeld", Description: desc})
	require.NoError(t, err)
	return tx
}

func TestAutoMatch_ByRFOnCreate(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	d.issuedInvoice("inv-1", "2026-0001")

	tx := manualTx(t, svc, a.ID, 12100, "Payment RF31 2026 0001")

	m, err := svc.GetMatches(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.Len(t, m.Payments, 1)
	assert.Equal(t, banking.ViaAuto, m.Payments[0].Via)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	assert.Equal(t, invoices.StatePaid, d.inv.byID["inv-1"].Settlement(now).State)
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.matched")
	assert.Equal(t, []string{"add inv-1"}, d.inv.useCase, "recorded through the invoices use case, which records its event")
	assert.NotContains(t, d.outbox.Subjects(), "invoices.payment.recorded", "not twice")
}

func TestAutoMatch_NotWithoutExactAmount(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	d.issuedInvoice("inv-1", "2026-0001")

	tx := manualTx(t, svc, a.ID, 12000, "Payment RF31 2026 0001")

	assert.Equal(t, banking.Unmatched, d.repo.txs[tx.ID].State())
}

func TestAutoMatch_ImportedStatement(t *testing.T) {
	svc, d := setupMatch(t)
	_, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	d.issuedInvoice("inv-1", "2026-0001")
	camt := fmt.Sprintf(camtWithRF, "121.00", "RF3120260001")

	imps, err := svc.Import(shopCtx(), bankingapp.Upload{Name: "rf.xml", Data: []byte(camt)}, "")

	require.NoError(t, err)
	require.Len(t, imps, 1)
	assert.Equal(t, invoices.StatePaid, d.inv.byID["inv-1"].Settlement(now).State)
}

func TestRule_AutoAppliesOnCreate(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	cost := "cost-1"
	_, err = svc.CreateRule(shopCtx(), banking.RuleInput{Name: "Bank fees", DescriptionContains: "fee", Direction: "out",
		LedgerAccountID: &cost, Active: true, Auto: true})
	require.NoError(t, err)

	tx := manualTx(t, svc, a.ID, -350, "Monthly fee")
	other := manualTx(t, svc, a.ID, -350, "Something else")

	assert.Equal(t, banking.Matched, d.repo.txs[tx.ID].State())
	assert.Equal(t, banking.Unmatched, d.repo.txs[other.ID].State())
	m, err := svc.GetMatches(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.Len(t, m.Allocations, 1)
	assert.Equal(t, banking.ViaRule, m.Allocations[0].Via)
}

func TestRule_NotAutoOnlySuggests(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	cost := "cost-1"
	_, err = svc.CreateRule(shopCtx(), banking.RuleInput{Name: "Fees", DescriptionContains: "fee", LedgerAccountID: &cost, Active: true})
	require.NoError(t, err)

	tx := manualTx(t, svc, a.ID, -350, "Monthly fee")

	assert.Equal(t, banking.Unmatched, d.repo.txs[tx.ID].State())
	s, err := svc.Suggest(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.NotNil(t, s.Rule)
	assert.Equal(t, "Fees", s.Rule.Name)
	assert.Equal(t, "cost-1", s.Categories[0].LedgerAccountID)
}

func TestLink_SplitOverInvoicesAndUnlink(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	d.issuedInvoice("inv-1", "2026-0001")
	d.issuedInvoice("inv-2", "2026-0002")
	tx := manualTx(t, svc, a.ID, 20000, "two invoices")

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1"})
	require.NoError(t, err)
	assert.Equal(t, banking.Partly, m.Transaction.State())
	assert.Equal(t, int64(12100), m.Transaction.LinkedMinor, "takes the invoice's open balance")

	m, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-2"})
	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State(), "the second takes what is left")
	assert.Equal(t, int64(12100-7900), d.inv.byID["inv-2"].Settlement(now).Balance)

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-2", AmountMinor: 1})
	assert.ErrorIs(t, err, banking.ErrLinkTooMuch)

	unlinked := m.Payments[0]
	m, err = svc.Unlink(shopCtx(), tx.ID, bankingapp.UnlinkInput{PaymentID: unlinked.PaymentID})
	require.NoError(t, err)
	assert.Len(t, m.Payments, 1)
	assert.Equal(t, banking.Partly, m.Transaction.State())
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.unmatched")
	assert.Equal(t, "delete "+unlinked.TargetID+" "+unlinked.PaymentID, d.inv.useCase[len(d.inv.useCase)-1],
		"deleted through the invoices use case (#173): its rules apply, its payment text follows")
	assert.NotContains(t, d.outbox.Subjects(), "invoices.payment.deleted", "the use case records it, not banking")
}

func TestLink_IncomingDocument(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	d.bookedBill("doc-1", "INV-55821")
	tx := manualTx(t, svc, a.ID, -6050, "inv 55821")

	s, err := svc.Suggest(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.NotEmpty(t, s.Documents)
	assert.Equal(t, "doc-1", s.Documents[0].ID)

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1"})
	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	assert.Equal(t, incoming.StatePaid, d.inc.byID["doc-1"].Settlement(now).State)
	assert.Equal(t, []string{"add doc-1"}, d.inc.useCase, "recorded through the incoming use case, which records its event (#210)")
	assert.NotContains(t, d.outbox.Subjects(), "incoming.payment.recorded", "not twice")

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "nope"})
	assert.Error(t, err)

	pay := m.Payments[0]
	m, err = svc.Unlink(shopCtx(), tx.ID, bankingapp.UnlinkInput{PaymentID: pay.PaymentID})
	require.NoError(t, err)
	assert.Empty(t, m.Payments)
	assert.Empty(t, d.inc.byID["doc-1"].Payments)
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.unmatched")
	assert.Equal(t, "delete doc-1 "+pay.PaymentID, d.inc.useCase[len(d.inc.useCase)-1],
		"deleted through the incoming use case (#210), not the repository")
	assert.NotContains(t, d.outbox.Subjects(), "incoming.payment.deleted", "the use case records it, not banking")
}

func TestLink_WrongDirection(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	d.issuedInvoice("inv-1", "2026-0001")
	tx := manualTx(t, svc, a.ID, -12100, "out")

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1", AmountMinor: 12100})
	assert.ErrorIs(t, err, banking.ErrLinkSign)
}

func TestLink_CategoryAndTransfer(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	cash, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
	require.NoError(t, err)
	tx := manualTx(t, svc, a.ID, -10000, "split")
	cost := "cost-1"

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{LedgerAccountID: &cost, AmountMinor: -2500, Note: "fees"})
	require.NoError(t, err)
	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{CounterAccountID: &cash.ID})
	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	require.Len(t, m.Allocations, 2)

	self := a.ID
	_, err = svc.Link(shopCtx(), manualTx(t, svc, a.ID, -1, "x").ID, bankingapp.LinkInput{CounterAccountID: &self})
	assert.ErrorIs(t, err, banking.ErrTransferSameAccount)

	m, err = svc.Unlink(shopCtx(), tx.ID, bankingapp.UnlinkInput{AllocationID: m.Allocations[0].ID})
	require.NoError(t, err)
	assert.Equal(t, banking.Partly, m.Transaction.State())
	_, err = svc.Unlink(shopCtx(), tx.ID, bankingapp.UnlinkInput{AllocationID: "nope"})
	assert.ErrorIs(t, err, banking.ErrLinkNotFound)
	_ = d
}

func TestMatchedTransactionCannotChange(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	cost := "cost-1"
	tx := manualTx(t, svc, a.ID, -100, "x")
	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{LedgerAccountID: &cost})
	require.NoError(t, err)

	assert.ErrorIs(t, svc.DeleteTransaction(shopCtx(), tx.ID), banking.ErrTransactionMatched)
	_, err = svc.UpdateTransaction(shopCtx(), tx.ID, banking.TransactionInput{BookingDate: now, AmountMinor: -200})
	assert.ErrorIs(t, err, banking.ErrTransactionMatched)
	_ = d
}

func TestPayout_FeeIsGrossLessPayout(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	stripe, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Stripe", Kind: banking.KindPaymentProvider,
		Provider: banking.ProviderStripe, Currency: "EUR", Active: true})
	require.NoError(t, err)
	d.match.orders = []banking.ProviderOrder{{OrderID: "o1", Number: "CO-1", TotalMinor: 5000}, {OrderID: "o2", Number: "CO-2", TotalMinor: 5000}}
	tx := manualTx(t, svc, a.ID, 9700, "STRIPE PAYOUT")

	s, err := svc.Suggest(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.Len(t, s.Providers, 1)

	p, err := svc.GetPayout(shopCtx(), tx.ID, stripe.ID)
	require.NoError(t, err)
	assert.Len(t, p.Orders, 2)
	assert.Equal(t, int64(10000), p.GrossMinor)
	assert.Equal(t, int64(300), p.FeeMinor)

	_, err = svc.GetPayout(shopCtx(), tx.ID, a.ID)
	assert.ErrorIs(t, err, banking.ErrInvalidProvider)
}

func TestRules_CRUD(t *testing.T) {
	svc, d := setupMatch(t)
	cost := "cost-1"
	r, err := svc.CreateRule(shopCtx(), banking.RuleInput{Name: "Rent", DescriptionContains: "rent", LedgerAccountID: &cost, Active: true})
	require.NoError(t, err)
	r, err = svc.UpdateRule(shopCtx(), r.ID, banking.RuleInput{Name: "Rent", DescriptionContains: "huur", LedgerAccountID: &cost, Auto: true})
	require.NoError(t, err)
	assert.True(t, r.Auto)
	list, err := svc.ListRules(shopCtx())
	require.NoError(t, err)
	assert.Len(t, list, 1)
	require.NoError(t, svc.DeleteRule(shopCtx(), r.ID))
	_, err = svc.UpdateRule(shopCtx(), r.ID, banking.RuleInput{Name: "x", DescriptionContains: "y", LedgerAccountID: &cost})
	assert.ErrorIs(t, err, banking.ErrRuleNotFound)
	assert.Contains(t, d.outbox.Subjects(), "bank.rule.deleted")
}

// camtWithRF is a one-entry CAMT.053 statement for the main account:
// money in, with an amount and a structured RF reference.
const camtWithRF = `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02">
<BkToCstmrStmt><Stmt><Id>1</Id>
<Acct><Id><IBAN>NL91ABNA0417164300</IBAN></Id><Ccy>EUR</Ccy></Acct>
<Ntry><Amt Ccy="EUR">%s</Amt><CdtDbtInd>CRDT</CdtDbtInd><BookgDt><Dt>2026-12-03</Dt></BookgDt>
<NtryDtls><TxDtls><Refs><EndToEndId>E2E-1</EndToEndId></Refs>
<RltdPties><Dbtr><Nm>Jan Voorbeeld</Nm></Dbtr></RltdPties>
<RmtInf><Strd><CdtrRefInf><Ref>%s</Ref></CdtrRefInf></Strd></RmtInf>
</TxDtls></NtryDtls></Ntry>
</Stmt></BkToCstmrStmt></Document>`

func TestMatchRecorded_aPaymentRecordedBeforeComesWithItsTransaction(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	bill := d.bookedBill("doc-1", "F-1")
	bill.Payments = []incoming.Payment{{ID: "dpay-1", DocumentID: "doc-1", PaidOn: now, AmountMinor: 6050}}
	tx := manualTx(t, svc, a.ID, -6050, "hosting")

	ok, err := svc.MatchRecorded(shopCtx(), tx.ID, banking.TargetIncoming, "doc-1", now, 6050)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, &tx.ID, d.inc.byID["doc-1"].Payments[0].BankTransactionID)
	assert.Equal(t, banking.Matched, d.repo.txs[tx.ID].State())
	assert.Equal(t, []string{"book doc-1 dpay-1"}, d.inc.useCase, "booked through the incoming use case (#224), which records its event")
	assert.NotContains(t, d.outbox.Subjects(), "incoming.payment.booked", "the use case records it, not banking")
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.matched")
	assert.Len(t, d.inc.byID["doc-1"].Payments, 1, "no second payment")

	ok, err = svc.MatchRecorded(shopCtx(), tx.ID, banking.TargetIncoming, "doc-1", now, 6050)
	require.NoError(t, err)
	assert.False(t, ok, "matched once: no payment waits any more")
}

func TestMatchRecorded_salesInvoiceAndRefusals(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	inv := d.issuedInvoice("inv-1", "2026-0001")
	inv.Payments = []invoices.Payment{{ID: "pay-1", InvoiceID: "inv-1", PaidOn: now, AmountMinor: 12100}}
	small := manualTx(t, svc, a.ID, 5000, "part")

	_, err = svc.MatchRecorded(shopCtx(), small.ID, banking.TargetInvoice, "inv-1", now, 12100)
	assert.Error(t, err, "more than the transaction holds")

	ok, err := svc.MatchRecorded(shopCtx(), small.ID, banking.TargetInvoice, "inv-1", now.AddDate(0, 0, -1), 5000)
	require.NoError(t, err)
	assert.False(t, ok, "no payment of that day and amount")

	tx := manualTx(t, svc, a.ID, 12100, "in full")
	ok, err = svc.MatchRecorded(shopCtx(), tx.ID, banking.TargetInvoice, "inv-1", now, 12100)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, &tx.ID, d.inv.byID["inv-1"].Payments[0].BankTransactionID)
	assert.Equal(t, "auto", d.inv.byID["inv-1"].Payments[0].BankLink)
	assert.Equal(t, []string{"book inv-1 pay-1"}, d.inv.useCase, "booked through the invoices use case (#224), which records its event")
	assert.NotContains(t, d.outbox.Subjects(), "invoices.payment.booked", "the use case records it, not banking")
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.matched")
}

func TestLink_matchesThePaymentRecordedAlreadyInsteadOfAddingOne(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	inv := d.issuedInvoice("inv-1", "2026-0001")
	// Imported, dated two days before the bank booked it.
	inv.Payments = []invoices.Payment{{ID: "imported", InvoiceID: "inv-1", PaidOn: now.AddDate(0, 0, -2), AmountMinor: 12100}}
	tx := manualTx(t, svc, a.ID, 12100, "in full")

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1", AmountMinor: 12100})
	require.NoError(t, err)
	require.Len(t, d.inv.byID["inv-1"].Payments, 1, "the invoice is not paid twice")
	assert.Equal(t, &tx.ID, d.inv.byID["inv-1"].Payments[0].BankTransactionID)
	assert.Equal(t, []string{"book inv-1 imported"}, d.inv.useCase, "booked through the invoices use case (#224), which records its event")
	assert.NotContains(t, d.outbox.Subjects(), "invoices.payment.booked", "the use case records it, not banking")
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.matched")
	assert.Equal(t, banking.Matched, d.repo.txs[tx.ID].State())
}

func TestLink_matchesTheSupplierPaymentRecordedAlreadyThroughTheUseCase(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	bill := d.bookedBill("doc-1", "F-1")
	bill.Payments = []incoming.Payment{{ID: "typed", DocumentID: "doc-1", PaidOn: now.AddDate(0, 0, -1), AmountMinor: 6050}}
	tx := manualTx(t, svc, a.ID, -6050, "hosting")

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1", AmountMinor: 6050})
	require.NoError(t, err)
	require.Len(t, d.inc.byID["doc-1"].Payments, 1, "the bill is not paid twice")
	assert.Equal(t, &tx.ID, d.inc.byID["doc-1"].Payments[0].BankTransactionID)
	assert.Equal(t, []string{"book doc-1 typed"}, d.inc.useCase, "booked through the incoming use case (#224), which records its event")
	assert.NotContains(t, d.outbox.Subjects(), "incoming.payment.booked", "the use case records it, not banking")
	assert.Contains(t, d.outbox.Subjects(), "bank.transaction.matched")
	assert.Equal(t, banking.Matched, d.repo.txs[tx.ID].State())
}

func TestLink_aPaymentFurtherApartIsAnotherPayment(t *testing.T) {
	svc, d := setupMatch(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	bill := d.bookedBill("doc-1", "F-1")
	bill.Payments = []incoming.Payment{{ID: "typed", DocumentID: "doc-1", PaidOn: now.AddDate(0, 0, -3), AmountMinor: 3000}}
	tx := manualTx(t, svc, a.ID, -3000, "part")

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1", AmountMinor: 3000})
	require.NoError(t, err)
	assert.Len(t, d.inc.byID["doc-1"].Payments, 2)
	assert.Nil(t, d.inc.byID["doc-1"].Payments[0].BankTransactionID)
}
