//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestBankingProposals_keepListRejectAndDrop(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	invRepo := repositories.NewInvoiceRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	var outID, invID string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var invoiceID, docID, supplierID string
		raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Example Software B.V.') RETURNING id`, &supplierID, tid)
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0001', 'EUR', 'en', 'Jan Voorbeeld', ?, ?) RETURNING id`, &invoiceID, tid, day, day)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, '2026-985941', ?, 'EUR') RETURNING id`, &docID, tid, supplierID, day)

		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		other := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Savings", Kind: banking.KindBank, Currency: "EUR", Active: true})
		in := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day, AmountMinor: 12100, Description: "2026-0001", Source: banking.SourceManual}
		out := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day.AddDate(0, 0, 1), AmountMinor: -25000, Source: banking.SourceManual}
		elsewhere := &banking.Transaction{TenantID: tid, AccountID: other.ID, BookingDate: day, AmountMinor: 500, Source: banking.SourceManual}
		for _, x := range []*banking.Transaction{in, out, elsewhere} {
			require.NoError(t, repo.CreateTransaction(ctx, x))
		}

		unmatched, err := repo.UnmatchedTransactions(ctx)
		require.NoError(t, err)
		assert.Len(t, unmatched, 3)

		ps := []banking.Proposal{
			{TenantID: tid, TransactionID: in.ID, Kind: banking.TargetInvoice, TargetID: invoiceID,
				Reasons: []banking.Reason{banking.ReasonNumber, banking.ReasonAmount}, CreatedAt: day},
			{TenantID: tid, TransactionID: out.ID, Kind: banking.TargetIncoming, TargetID: docID,
				Reasons: []banking.Reason{banking.ReasonNumber, banking.ReasonAmount, banking.ReasonName}, CreatedAt: day},
		}
		require.NoError(t, repo.AddProposals(ctx, ps))
		require.NotEmpty(t, ps[0].ID)

		list, total, err := repo.ListOpenProposals(ctx, banking.ProposalFilter{AccountID: main.ID})
		require.NoError(t, err)
		require.Equal(t, 2, total)
		assert.Equal(t, out.ID, list[0].Transaction.ID, "newest transaction first")
		assert.Equal(t, "2026-985941", list[0].Label)
		assert.Equal(t, "Example Software B.V.", list[0].PartyName)
		assert.Equal(t, banking.TargetIncoming, list[0].Kind)
		assert.Equal(t, []banking.Reason{banking.ReasonNumber, banking.ReasonAmount, banking.ReasonName}, list[0].Reasons)
		assert.Equal(t, "2026-0001", list[1].Label)
		assert.Equal(t, "Jan Voorbeeld", list[1].PartyName)
		_, total, err = repo.ListOpenProposals(ctx, banking.ProposalFilter{AccountID: other.ID})
		require.NoError(t, err)
		assert.Zero(t, total)

		// Rejected: kept, not listed, not rejected twice.
		require.NoError(t, repo.RejectProposal(ctx, ps[1].ID, day))
		assert.ErrorIs(t, repo.RejectProposal(ctx, ps[1].ID, day), banking.ErrProposalNotFound)
		all, err := repo.Proposals(ctx)
		require.NoError(t, err)
		assert.Len(t, all, 2)
		got, err := repo.GetProposal(ctx, ps[1].ID)
		require.NoError(t, err)
		assert.False(t, got.Open())

		// A matched transaction's proposal is not listed.
		p := invoices.Payment{InvoiceID: invoiceID, PaidOn: day, AmountMinor: 100, BankTransactionID: &in.ID, BankLink: "manual"}
		require.NoError(t, invRepo.AddPayment(ctx, &p))
		_, total, err = repo.ListOpenProposals(ctx, banking.ProposalFilter{})
		require.NoError(t, err)
		assert.Zero(t, total)

		// Dropping by document takes the open one, keeps the rejected one.
		require.NoError(t, repo.DropOpenProposals(ctx, elsewhere.ID, banking.TargetInvoice, invoiceID))
		all, err = repo.Proposals(ctx)
		require.NoError(t, err)
		require.Len(t, all, 1)
		assert.Equal(t, ps[1].ID, all[0].ID)
		require.NoError(t, repo.DeleteProposals(ctx, []string{ps[1].ID}))
		_, err = repo.GetProposal(ctx, ps[1].ID)
		assert.ErrorIs(t, err, banking.ErrProposalNotFound)
		outID, invID = out.ID, invoiceID
		return nil
	}))

	// A second open proposal of one transaction is refused.
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return repo.AddProposals(ctx, []banking.Proposal{
			{TenantID: tid, TransactionID: outID, Kind: banking.TargetInvoice, TargetID: invID},
			{TenantID: tid, TransactionID: outID, Kind: banking.TargetInvoice, TargetID: invID},
		})
	})
	assert.Error(t, err)

	// Another shop sees none of them.
	_, other := newTestTenant()
	require.NoError(t, tenant.WithTenant(other, gdb, func(ctx context.Context) error {
		all, err := repo.Proposals(ctx)
		require.NoError(t, err)
		assert.Empty(t, all)
		return nil
	}))
}
