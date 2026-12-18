//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestPaymentBatches_ItemsPaidAndOpen(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	var batchID string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var supplierID, docA, docB string
		raw(`INSERT INTO suppliers (tenant_id, name, iban, bic) VALUES (?, 'Beispiel GmbH', 'NL20INGB0001234567', 'INGBNL2A') RETURNING id`, &supplierID, tid)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-1', ?, 'EUR') RETURNING id`, &docA, tid, supplierID, day)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-2', ?, 'EUR') RETURNING id`, &docB, tid, supplierID, day)

		details, err := repo.SupplierBankDetails(ctx, []string{supplierID})
		require.NoError(t, err)
		assert.Equal(t, banking.SupplierBank{Name: "Beispiel GmbH", IBAN: "NL20INGB0001234567", BIC: "INGBNL2A"}, details[supplierID])

		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
		b := &banking.PaymentBatch{TenantID: tid, AccountID: main.ID, ExecutionDate: day, CreatedAt: day, Items: []banking.BatchItem{
			{DocumentID: docA, AmountMinor: 12100, CreditorName: "Beispiel GmbH", CreditorIBAN: "NL20INGB0001234567", Remittance: "INV-1"},
			{DocumentID: docB, AmountMinor: 5000, CreditorName: "Beispiel GmbH", CreditorIBAN: "NL20INGB0001234567", CreditorReference: "RF18539007547034"},
		}}
		require.NoError(t, repo.CreateBatch(ctx, b))
		require.NotEmpty(t, b.Items[1].ID)

		open, err := repo.OpenItems(ctx, []string{docA, docB})
		require.NoError(t, err)
		require.Len(t, open, 2)
		assert.False(t, open[0].Exported)

		require.NoError(t, repo.MarkExported(ctx, b.ID, day))
		out := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day, AmountMinor: -12100, Source: banking.SourceManual}
		require.NoError(t, repo.CreateTransaction(ctx, out))
		p := incoming.Payment{DocumentID: docA, PaidOn: day, AmountMinor: 12100, BankTransactionID: &out.ID, BankLink: "manual", BatchItemID: &b.Items[0].ID}
		require.NoError(t, docRepo.AddPayment(ctx, &p))

		got, err := repo.GetBatch(ctx, b.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(12100), got.Items[0].PaidMinor)
		assert.Equal(t, "RF18539007547034", got.Items[1].CreditorReference)
		assert.Equal(t, banking.BatchExported, got.Status())
		assert.Equal(t, int64(5000), got.OpenMinor())

		open, err = repo.OpenItems(ctx, nil)
		require.NoError(t, err)
		require.Len(t, open, 1)
		assert.Equal(t, docB, open[0].DocumentID)
		assert.True(t, open[0].Exported)

		doc, err := docRepo.Get(ctx, docA)
		require.NoError(t, err)
		require.Len(t, doc.Payments, 1)
		assert.Equal(t, b.Items[0].ID, *doc.Payments[0].BatchItemID)

		list, err := repo.ListBatches(ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Len(t, list[0].Items, 2)
		batchID = b.ID
		return nil
	}))

	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error { return repo.DeleteBatch(ctx, batchID) })
	assert.ErrorIs(t, err, banking.ErrBatchPaid, "a paid item keeps its batch")
}

func TestPaymentBatches_DeleteUnpaid(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var supplierID, doc string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Beispiel GmbH') RETURNING id`, tid).Scan(&supplierID).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-9', ?, 'EUR') RETURNING id`, tid, supplierID, day).Scan(&doc).Error)
		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
		b := &banking.PaymentBatch{TenantID: tid, AccountID: main.ID, ExecutionDate: day, CreatedAt: day, Items: []banking.BatchItem{
			{DocumentID: doc, AmountMinor: 100, CreditorName: "Beispiel GmbH", CreditorIBAN: "NL20INGB0001234567"}}}
		require.NoError(t, repo.CreateBatch(ctx, b))
		require.NoError(t, repo.DeleteBatch(ctx, b.ID))
		_, err := repo.GetBatch(ctx, b.ID)
		assert.ErrorIs(t, err, banking.ErrBatchNotFound)
		assert.ErrorIs(t, repo.DeleteBatch(ctx, b.ID), banking.ErrBatchNotFound)
		return nil
	}))
}

func TestPaymentBatches_RevolutDraft(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	conns := repositories.NewBankConnectionRepo()
	tid, ctx := newTestTenant()
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var supplierID, doc string
		raw(`INSERT INTO suppliers (tenant_id, name, iban) VALUES (?, 'Beispiel GmbH', 'NL20INGB0001234567') RETURNING id`, &supplierID, tid)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-1', ?, 'EUR') RETURNING id`, &doc, tid, supplierID, day)
		rev := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Revolut EUR", Kind: banking.KindBank, Currency: "EUR", Active: true})

		b := &banking.PaymentBatch{TenantID: tid, AccountID: rev.ID, Method: banking.MethodRevolut, ExecutionDate: day, CreatedAt: day, Items: []banking.BatchItem{
			{DocumentID: doc, AmountMinor: 12100, CreditorName: "Beispiel GmbH", CreditorIBAN: "NL20INGB0001234567", Remittance: "INV-1"},
		}}
		require.NoError(t, repo.CreateBatch(ctx, b))
		got, err := repo.GetBatch(ctx, b.ID)
		require.NoError(t, err)
		assert.Equal(t, banking.MethodRevolut, got.Method)
		assert.Equal(t, banking.BatchDraft, got.Status())
		open, err := repo.OpenItems(ctx, []string{doc})
		require.NoError(t, err)
		require.Len(t, open, 1)
		assert.Equal(t, banking.MethodRevolut, open[0].Method, "the document says it waits in a Revolut draft")

		require.NoError(t, repo.MarkSentToRevolut(ctx, b.ID, "draft-1", day.Add(time.Hour)))
		assert.ErrorIs(t, repo.MarkSentToRevolut(ctx, b.ID, "draft-2", day), banking.ErrBatchRevolutSent, "once")
		got, err = repo.GetBatch(ctx, b.ID)
		require.NoError(t, err)
		assert.Equal(t, "draft-1", got.RevolutDraftID)
		assert.Equal(t, banking.BatchExported, got.Status())

		list, err := repo.ListBatches(ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, banking.MethodRevolut, list[0].Method)

		// The shop's choice of paying account.
		st, err := conns.GetSettings(ctx)
		require.NoError(t, err)
		st.SetRevolutDrafts(true, rev.ID, day)
		require.NoError(t, conns.SaveSettings(ctx, st))
		st, err = conns.GetSettings(ctx)
		require.NoError(t, err)
		assert.True(t, st.RevolutDrafts)
		assert.Equal(t, rev.ID, st.RevolutDraftsAccountID)
		st.SetRevolutDrafts(true, "", day)
		require.NoError(t, conns.SaveSettings(ctx, st))
		st, err = conns.GetSettings(ctx)
		require.NoError(t, err)
		assert.Empty(t, st.RevolutDraftsAccountID)
		return nil
	}))
}
