package banking_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// memProposals keeps proposed matches in memory.
type memProposals struct {
	d    matchDeps
	rows map[string]banking.Proposal
}

func (m *memProposals) UnmatchedTransactions(context.Context) ([]banking.Transaction, error) {
	var out []banking.Transaction
	for _, t := range m.d.repo.txs {
		if t.LinkedMinor == 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *memProposals) Proposals(context.Context) ([]banking.Proposal, error) {
	var out []banking.Proposal
	for _, p := range m.rows {
		out = append(out, p)
	}
	return out, nil
}

func (m *memProposals) AddProposals(_ context.Context, ps []banking.Proposal) error {
	for _, p := range ps {
		p.ID = m.d.repo.next("prop")
		m.rows[p.ID] = p
	}
	return nil
}

func (m *memProposals) DeleteProposals(_ context.Context, ids []string) error {
	for _, id := range ids {
		delete(m.rows, id)
	}
	return nil
}

func (m *memProposals) DropOpenProposals(_ context.Context, txID string, kind banking.Target, targetID string) error {
	for id, p := range m.rows {
		if p.Open() && (p.TransactionID == txID || (targetID != "" && p.Kind == kind && p.TargetID == targetID)) {
			delete(m.rows, id)
		}
	}
	return nil
}

func (m *memProposals) GetProposal(_ context.Context, id string) (*banking.Proposal, error) {
	p, ok := m.rows[id]
	if !ok {
		return nil, banking.ErrProposalNotFound
	}
	return &p, nil
}

func (m *memProposals) RejectProposal(_ context.Context, id string, at time.Time) error {
	p, ok := m.rows[id]
	if !ok || !p.Open() {
		return banking.ErrProposalNotFound
	}
	p.RejectedAt = &at
	m.rows[id] = p
	return nil
}

func (m *memProposals) ListOpenProposals(_ context.Context, f banking.ProposalFilter) ([]banking.ProposalView, int, error) {
	var out []banking.ProposalView
	for _, p := range m.rows {
		t := m.d.repo.txs[p.TransactionID]
		if !p.Open() || t.LinkedMinor != 0 || (f.AccountID != "" && t.AccountID != f.AccountID) {
			continue
		}
		v := banking.ProposalView{Proposal: p, Transaction: t}
		if inv, ok := m.d.inv.byID[p.TargetID]; ok {
			v.Label, v.PartyName = inv.Number, inv.BillTo.Name
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, len(out), nil
}

func (m *memProposals) open() []banking.Proposal {
	var out []banking.Proposal
	for _, p := range m.rows {
		if p.Open() {
			out = append(out, p)
		}
	}
	return out
}

func setupProposals(t *testing.T) (*bankingapp.Service, matchDeps, *memProposals, string) {
	svc, d := setupMatch(t)
	p := &memProposals{d: d, rows: map[string]banking.Proposal{}}
	svc = svc.WithProposals(p)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	return svc, d, p, a.ID
}

func TestProposals_madeForANewTransactionNamingItsInvoice(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	d.issuedInvoice("inv-1", "2026-0001")
	d.issuedInvoice("inv-2", "2026-0002")

	tx := manualTx(t, svc, acc, 12100, "Factuur 2026-0001")

	assert.Equal(t, banking.Unmatched, d.repo.txs[tx.ID].State(), "a proposal books nothing")
	open := p.open()
	require.Len(t, open, 1)
	assert.Equal(t, tx.ID, open[0].TransactionID)
	assert.Equal(t, "inv-1", open[0].TargetID)
	assert.Contains(t, open[0].Reasons, banking.ReasonNumber)
}

func TestProposals_notForATie(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	d.issuedInvoice("inv-1", "2026-0001")
	d.issuedInvoice("inv-2", "2026-0002")

	manualTx(t, svc, acc, 12100, "thanks")

	assert.Empty(t, p.open())
}

func TestProposals_searchFindsThemForTransactionsAlreadyThere(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	// The transaction came before its invoice was issued.
	tx := manualTx(t, svc, acc, 12100, "Factuur 2026-0001")
	require.Empty(t, p.open())
	d.issuedInvoice("inv-1", "2026-0001")

	run, err := svc.SearchProposals(shopCtx())

	require.NoError(t, err)
	assert.Equal(t, 1, run.Added)
	assert.Equal(t, 1, run.Open)
	require.Len(t, p.open(), 1)
	assert.Equal(t, tx.ID, p.open()[0].TransactionID)
	assert.Contains(t, d.outbox.Subjects(), "bank.match_proposals.updated")

	again, err := svc.SearchProposals(shopCtx())
	require.NoError(t, err)
	assert.Equal(t, 0, again.Added, "an open proposal is not made twice")
	assert.Len(t, p.open(), 1)
}

func TestProposals_searchDropsOneThatNoLongerFits(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	inv := d.issuedInvoice("inv-1", "2026-0001")
	manualTx(t, svc, acc, 12100, "Factuur 2026-0001")
	require.Len(t, p.open(), 1)
	// Paid some other way since: nothing left open of it.
	inv.Payments = append(inv.Payments, invoices.Payment{ID: "cash", InvoiceID: inv.ID, AmountMinor: 12100, PaidOn: now})

	run, err := svc.SearchProposals(shopCtx())

	require.NoError(t, err)
	assert.Equal(t, 1, run.Dropped)
	assert.Empty(t, p.open())
}

func TestProposals_confirmMatchesByHand(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	d.issuedInvoice("inv-1", "2026-0001")
	tx := manualTx(t, svc, acc, 12100, "Factuur 2026-0001")
	views, total, err := svc.ListProposals(shopCtx(), banking.ProposalFilter{AccountID: acc})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	assert.Equal(t, "2026-0001", views[0].Label)
	assert.Equal(t, tx.ID, views[0].Transaction.ID)

	m, err := svc.ConfirmProposal(shopCtx(), views[0].ID)

	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	require.Len(t, m.Payments, 1)
	assert.Equal(t, banking.ViaManual, m.Payments[0].Via)
	assert.Equal(t, invoices.StatePaid, d.inv.byID["inv-1"].Settlement(now).State)
	assert.Empty(t, p.rows, "the match itself is the record now")
	assert.Contains(t, d.outbox.Subjects(), "bank.match_proposal.confirmed")
	_, total, err = svc.ListProposals(shopCtx(), banking.ProposalFilter{AccountID: acc})
	require.NoError(t, err)
	assert.Zero(t, total)
}

func TestProposals_confirmAStaleOneTakesItAway(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	inv := d.issuedInvoice("inv-1", "2026-0001")
	manualTx(t, svc, acc, 12100, "Factuur 2026-0001")
	id := p.open()[0].ID
	inv.Payments = append(inv.Payments, invoices.Payment{ID: "part", InvoiceID: inv.ID, AmountMinor: 100, PaidOn: now})

	_, err := svc.ConfirmProposal(shopCtx(), id)

	assert.ErrorIs(t, err, banking.ErrProposalStale)
	assert.Empty(t, p.rows)
}

func TestProposals_rejectIsRemembered(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	d.issuedInvoice("inv-1", "2026-0001")
	manualTx(t, svc, acc, 12100, "Factuur 2026-0001")
	id := p.open()[0].ID

	require.NoError(t, svc.RejectProposal(shopCtx(), id))

	assert.Empty(t, p.open())
	assert.Contains(t, d.outbox.Subjects(), "bank.match_proposal.rejected")
	run, err := svc.SearchProposals(shopCtx())
	require.NoError(t, err)
	assert.Zero(t, run.Added, "a rejected proposal is not made again")
	assert.ErrorIs(t, svc.RejectProposal(shopCtx(), id), banking.ErrProposalNotFound)
}

func TestProposals_aMatchByHandDropsThem(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	d.issuedInvoice("inv-1", "2026-0001")
	tx := manualTx(t, svc, acc, 12100, "Factuur 2026-0001")
	cost := "cost-1"

	_, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{LedgerAccountID: &cost, AmountMinor: 100})

	require.NoError(t, err)
	assert.Empty(t, p.open())
}

func TestProposals_confirmAll(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	d.issuedInvoice("inv-1", "2026-0001")
	inv2 := d.issuedInvoice("inv-2", "2026-0002")
	manualTx(t, svc, acc, 12100, "Factuur 2026-0001")
	manualTx(t, svc, acc, 12100, "Factuur 2026-0002")
	require.Len(t, p.open(), 2)
	var ids []string
	for _, x := range p.open() {
		ids = append(ids, x.ID)
	}
	inv2.Payments = append(inv2.Payments, invoices.Payment{ID: "part", InvoiceID: inv2.ID, AmountMinor: 100, PaidOn: now})

	res, err := svc.ConfirmProposals(shopCtx(), append(ids, "gone"))

	require.NoError(t, err)
	assert.Equal(t, 1, res.Confirmed)
	assert.Equal(t, 2, res.Skipped, "the stale one and the unknown one")
	assert.Equal(t, invoices.StatePaid, d.inv.byID["inv-1"].Settlement(now).State)
}

// searchCount counts the looks for matches; other calls are not expected.
type searchCount struct {
	banking.ProposalRepository
	looked int
}

func (s *searchCount) UnmatchedTransactions(context.Context) ([]banking.Transaction, error) {
	s.looked++
	return nil, nil
}
func (s *searchCount) Proposals(context.Context) ([]banking.Proposal, error)  { return nil, nil }
func (s *searchCount) AddProposals(context.Context, []banking.Proposal) error { return nil }
func (s *searchCount) DeleteProposals(context.Context, []string) error        { return nil }

func TestSyncer_looksForMatchesAfterReadingTheBanks(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	connect(t, svc, fd)
	count := &searchCount{}
	svc.WithProposals(count)

	require.NoError(t, svc.Syncer().Run(context.Background()))

	assert.Equal(t, 1, count.looked)
	assert.Contains(t, fd.outbox.Subjects(), "bank.match_proposals.updated")
}

// paidOnIssueDate is an issued invoice dated today, due after the payment
// term: a customer who pays at once pays far from the due date.
func (d matchDeps) paidOnIssueDate(id, number string, termDays int) *invoices.Invoice {
	inv := d.issuedInvoice(id, number)
	issued, due := now, now.AddDate(0, 0, termDays)
	inv.IssueDate, inv.DueDate = &issued, &due
	return inv
}

func TestProposals_invoicePaidOnItsIssueDate(t *testing.T) {
	for _, term := range []int{14, 30, 60} {
		svc, d, p, acc := setupProposals(t)
		d.paidOnIssueDate("inv-1", "2026-0001", term)

		tx, err := svc.CreateTransaction(shopCtx(), acc, banking.TransactionInput{BookingDate: now, AmountMinor: 12100,
			CounterpartyName: "Jan Voorbeeld", Description: "thanks"})
		require.NoError(t, err)

		open := p.open()
		require.Len(t, open, 1, "term %d days", term)
		assert.Equal(t, tx.ID, open[0].TransactionID)
		assert.Equal(t, "inv-1", open[0].TargetID)
		assert.Contains(t, open[0].Reasons, banking.ReasonDate, "near its issue date")
	}
}

func TestProposals_incomingDocumentPaidOnItsDocumentDate(t *testing.T) {
	for _, term := range []int{14, 30, 60} {
		svc, d, p, acc := setupProposals(t)
		doc := d.bookedBill("bill-1", "")
		dated, due := now, now.AddDate(0, 0, term)
		doc.DocumentDate, doc.DueDate = &dated, &due

		tx, err := svc.CreateTransaction(shopCtx(), acc, banking.TransactionInput{BookingDate: now, AmountMinor: -6050,
			CounterpartyName: "Example Cloud", Description: "hosting"})
		require.NoError(t, err)

		open := p.open()
		require.Len(t, open, 1, "term %d days", term)
		assert.Equal(t, tx.ID, open[0].TransactionID)
		assert.Equal(t, "bill-1", open[0].TargetID)
		assert.Contains(t, open[0].Reasons, banking.ReasonDate, "near its document date")
	}
}

func TestProposals_notForTwoInvoicesOfTheCustomerNearThePayment(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	d.paidOnIssueDate("inv-1", "2026-0001", 30)
	d.paidOnIssueDate("inv-2", "2026-0002", 30)

	_, err := svc.CreateTransaction(shopCtx(), acc, banking.TransactionInput{BookingDate: now, AmountMinor: 12100,
		CounterpartyName: "Jan Voorbeeld", Description: "thanks"})
	require.NoError(t, err)

	assert.Empty(t, p.open(), "either could be the one paid")
}
