//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/incoming"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type incomingSeed struct {
	supplierID, vatID, expense, revenue string
}

func seedIncoming(t *testing.T, ctx context.Context, db *gorm.DB) incomingSeed {
	t.Helper()
	tid := tenant.IDFromContext(ctx)
	now := time.Now().UTC()
	sup := &suppliersDomain.Supplier{TenantID: tid, Name: "Beispiel GmbH", Status: suppliersDomain.SupplierStatusActive, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, repositories.NewSupplierRepo(db).Create(ctx, sup))
	var s incomingSeed
	s.supplierID = sup.ID
	tx := db.WithContext(ctx)
	raw := func(q string, out *string, args ...any) { require.NoError(t, tx.Raw(q, args...).Scan(out).Error, q) }
	raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, '21%', 'purchase', 2100) RETURNING id`, &s.vatID, tid)
	raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '4100', 'Office', 'expenses') RETURNING id`, &s.expense, tid)
	raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '8000', 'Sales', 'revenue') RETURNING id`, &s.revenue, tid)
	return s
}

func TestIncomingDocumentRepo_ReadsSelfAssessedFromTheVATCode(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		var rc string
		require.NoError(t, gdb.WithContext(ctx).Raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points, boxes)
			VALUES (?, 'EU 21%', 'purchase', 2100, '["4b","5b"]') RETURNING id`, tenantID).Scan(&rc).Error)
		date, now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Now().UTC()
		d := &incoming.Document{
			TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, SupplierID: &s.supplierID,
			DocumentDate: &date, Currency: "EUR",
			Lines: []incoming.Line{
				{Description: "Local", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &s.vatID, VATRateBasisPoints: 2100},
				{Description: "From the EU", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &rc, VATRateBasisPoints: 2100},
				{Description: "No code", QuantityMilli: 1000, UnitPriceMinor: 100},
			},
			CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, repo.Create(ctx, d))

		got, err := repo.Get(ctx, d.ID)
		require.NoError(t, err)
		require.Len(t, got.Lines, 3)
		assert.Equal(t, []bool{false, true, false}, []bool{got.Lines[0].SelfAssessed, got.Lines[1].SelfAssessed, got.Lines[2].SelfAssessed})
		tot := got.Totals()
		assert.Equal(t, int64(210), tot.SelfAssessedVAT)
		assert.Equal(t, int64(2100+210), tot.Gross, "the self-assessed VAT is not payable")
		return nil
	}))
}

func TestIncomingDocumentRepo_RoundTripPaymentsFilesAndSearch(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		date, due := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
		now := time.Now().UTC()
		d := &incoming.Document{
			TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, SupplierID: &s.supplierID,
			Reference: "F-2026-17", DocumentDate: &date, DueDate: &due, Currency: "EUR", Notes: "toner",
			Lines:     []incoming.Line{{Description: "Paper", QuantityMilli: 2000, UnitPriceMinor: 1000, VATCodeID: &s.vatID, VATRateBasisPoints: 2100, LedgerAccountID: &s.expense}},
			CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, repo.Create(ctx, d))
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: d.ID, FileName: "scan.pdf", ContentType: "application/pdf", SizeBytes: 5,
			SHA256: "ab0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcd", URL: "mem://scan", CreatedAt: now}))

		require.NoError(t, d.Book(now))
		require.NoError(t, repo.Update(ctx, d))
		p := incoming.Payment{DocumentID: d.ID, PaidOn: date, AmountMinor: 1000, CreatedAt: now}
		require.NoError(t, repo.AddPayment(ctx, &p))

		got, err := repo.Get(ctx, d.ID)
		require.NoError(t, err)
		assert.Equal(t, incoming.Booked, got.Status)
		assert.Equal(t, "Beispiel GmbH", got.SupplierName)
		assert.Equal(t, date, *got.DocumentDate)
		require.Len(t, got.Lines, 1)
		assert.Equal(t, s.expense, *got.Lines[0].LedgerAccountID)
		assert.Equal(t, int64(2420), got.Totals().Gross)
		require.Len(t, got.Payments, 1)
		require.Len(t, got.Attachments, 1)
		assert.Equal(t, "scan.pdf", got.Attachments[0].FileName)

		for _, q := range []string{"2026-17", "beispiel", "paper", "scan", "toner"} {
			list, err := repo.List(ctx, incoming.Filter{Query: q})
			require.NoError(t, err)
			assert.Len(t, list, 1, q)
		}
		none, err := repo.List(ctx, incoming.Filter{Kind: incoming.Receipt})
		require.NoError(t, err)
		assert.Empty(t, none)
		from := date.AddDate(0, 0, 1)
		none, err = repo.List(ctx, incoming.Filter{From: &from})
		require.NoError(t, err)
		assert.Empty(t, none)

		require.NoError(t, repo.DeletePayment(ctx, d.ID, p.ID))
		assert.ErrorIs(t, repo.DeletePayment(ctx, d.ID, p.ID), incoming.ErrPaymentNotFound)
		return nil
	}))
}

func TestIncomingDocumentRepo_CategoryIsACostAccount(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		now := time.Now().UTC()
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.Receipt, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now,
			Lines: []incoming.Line{{Description: "x", QuantityMilli: 1000, UnitPriceMinor: 1, LedgerAccountID: &s.revenue}}}
		return repo.Create(ctx, d)
	})
	assert.ErrorIs(t, err, incoming.ErrCategoryNotCost)
}

func TestIncomingDocumentRepo_DuplicateCandidatesAndReceivingLink(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()
	const hash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		now := time.Now().UTC()
		po := procurementDomain.PurchaseOrder{TenantID: tenantID, SupplierID: &s.supplierID, Status: procurementDomain.PurchaseOrderStatusSent, CurrencyCode: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repositories.NewPurchaseOrderRepo(gdb).Create(ctx, &po))
		rec := procurementDomain.ReceivingRecord{TenantID: tenantID, PurchaseOrderID: po.ID, InvoiceFileURL: "mem://po.pdf", InvoiceFileName: "po.pdf",
			ContentType: "application/pdf", Status: procurementDomain.ReceivingRecordStatusPendingReview, ContentHash: hash, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repositories.NewReceivingRecordRepo(gdb).Create(ctx, &rec))

		linked := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, SupplierID: &s.supplierID,
			Currency: "EUR", ReceivingRecordID: &rec.ID, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, linked))
		byRec, err := repo.FindByReceivingRecord(ctx, rec.ID)
		require.NoError(t, err)
		assert.Equal(t, po.ID, *byRec.PurchaseOrderID)
		require.Len(t, byRec.Attachments, 1)
		assert.True(t, byRec.Attachments[0].FromReceiving)
		assert.Equal(t, "po.pdf", byRec.Attachments[0].FileName)

		// Another upload of the same file, no supplier yet.
		loose := &incoming.Document{TenantID: tenantID, Kind: incoming.Receipt, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, loose))
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: loose.ID, FileName: "again.pdf", ContentType: "application/pdf", SizeBytes: 1, SHA256: hash, URL: "mem://again", CreatedAt: now}))
		again, err := repo.Get(ctx, loose.ID)
		require.NoError(t, err)

		candidates, err := repo.Candidates(ctx, *again)
		require.NoError(t, err)
		require.Len(t, candidates, 1)
		assert.Equal(t, linked.ID, candidates[0].ID)
		assert.Equal(t, []incoming.Reason{incoming.SameFile}, incoming.Duplicates(*again, candidates, nil)[0].Reasons)

		// A second document for the same receiving is refused.
		twice := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", ReceivingRecordID: &rec.ID, CreatedAt: now, UpdatedAt: now}
		return repo.Create(ctx, twice)
	})
	assert.Error(t, err)
}

// A credit note keeps the number of the invoice it corrects, is found by
// it, and learns and reads its supplier's memory as a purchase invoice.
func TestIncomingDocumentRepo_CreditNote(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		date, now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Now().UTC()
		d, err := incoming.New(tenantID, incoming.CreditNote, "EUR", now)
		require.NoError(t, err)
		require.NoError(t, d.Revise(incoming.Input{SupplierID: &s.supplierID, Reference: "NC 2026/12", CorrectsReference: "FAC FRA1/4685",
			DocumentDate: &date, Currency: "EUR",
			Lines: []incoming.Line{{Description: "Rice 6 x 5kg", QuantityMilli: 18000, UnitPriceMinor: 895, VATCodeID: &s.vatID, LedgerAccountID: &s.expense}}}, now))
		require.NoError(t, repo.Create(ctx, d))
		require.NoError(t, d.Book(now))
		require.NoError(t, repo.Update(ctx, d))

		got, err := repo.Get(ctx, d.ID)
		require.NoError(t, err)
		assert.Equal(t, incoming.CreditNote, got.Kind)
		assert.Equal(t, "FAC FRA1/4685", got.CorrectsReference)
		assert.Equal(t, int64(16110), got.Totals().Gross)
		assert.Equal(t, int64(-16110), got.Settlement(now).Balance)

		list, err := repo.List(ctx, incoming.Filter{Kind: incoming.CreditNote, Query: "FRA1/4685"})
		require.NoError(t, err)
		assert.Len(t, list, 1)

		require.NoError(t, repo.Remember(ctx, got.Lessons()))
		for _, k := range []incoming.Kind{incoming.PurchaseInvoice, incoming.CreditNote} {
			m, err := repo.Memory(ctx, s.supplierID, k)
			require.NoError(t, err)
			require.NotNil(t, m.Usual, k)
			assert.Equal(t, s.expense, *m.Usual.LedgerAccountID, k)
		}
		return nil
	}))
}
