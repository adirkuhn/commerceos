//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestIncomingRecognition_RoundTripAndMemory(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()
	var seed incomingSeed

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		now := time.Now().UTC().Truncate(time.Second)
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))

		none, err := repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		assert.Nil(t, none)

		total := int64(12100)
		rec := incoming.NewRecognition(*d, now)
		rec.Status, rec.Source, rec.ReadTotalMinor, rec.ReadAt = incoming.ReadDone, "ocr", &total, &now
		rec.Marks[incoming.FieldReference] = incoming.MarkRead
		origin := incoming.Origin{Source: "ocr", Reason: incoming.ReasonSupplierMatch, Matched: []string{"iban"}}
		rec.Origins = map[incoming.Field]incoming.Origin{incoming.FieldSupplier: origin}
		rec.LineOrigins = []incoming.LineOrigin{{Source: "ai", Category: incoming.FromEarlier, DocumentID: d.ID}}
		rec.Touch(incoming.FieldDueDate)
		rec.Supplier = incoming.ReadSupplier{Name: "Beispiel GmbH", IBAN: "NL91ABNA0417164300"}
		require.NoError(t, repo.SaveRecognition(ctx, rec))
		rec.Status = incoming.ReadFailed
		require.NoError(t, repo.SaveRecognition(ctx, rec), "saving again replaces it")

		got, err := repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		assert.Equal(t, incoming.ReadFailed, got.Status)
		assert.Equal(t, "ocr", got.Source)
		assert.Equal(t, incoming.MarkRead, got.Marks[incoming.FieldReference])
		assert.True(t, got.IsTouched(incoming.FieldDueDate))
		assert.Equal(t, origin, got.Origins[incoming.FieldSupplier])
		assert.Equal(t, rec.LineOrigins, got.LineOrigins)
		assert.Equal(t, "NL91ABNA0417164300", got.Supplier.IBAN)
		assert.Equal(t, total, *got.ReadTotalMinor)

		require.NoError(t, repo.Remember(ctx, []incoming.MemoryEntry{
			{SupplierID: s.supplierID, Kind: incoming.PurchaseInvoice, DescriptionKey: "paper", Remembered: incoming.Remembered{LedgerAccountID: &s.expense, VATCodeID: &s.vatID, DocumentID: d.ID}},
			{SupplierID: s.supplierID, Kind: incoming.PurchaseInvoice, DescriptionKey: "", Remembered: incoming.Remembered{LedgerAccountID: &s.expense, DocumentID: d.ID}},
		}))
		require.NoError(t, repo.Remember(ctx, []incoming.MemoryEntry{
			{SupplierID: s.supplierID, Kind: incoming.PurchaseInvoice, DescriptionKey: "paper", Remembered: incoming.Remembered{VATCodeID: &s.vatID}},
		}), "a later lesson replaces an earlier one")
		mem, err := repo.Memory(ctx, s.supplierID, incoming.PurchaseInvoice)
		require.NoError(t, err)
		require.NotNil(t, mem.Usual)
		assert.Equal(t, s.expense, *mem.Usual.LedgerAccountID)
		assert.Nil(t, mem.Lines["paper"].LedgerAccountID)
		other, err := repo.Memory(ctx, s.supplierID, incoming.Receipt)
		require.NoError(t, err)
		assert.True(t, other.Empty())

		seed = s
		return nil
	}))
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return repo.Remember(ctx, []incoming.MemoryEntry{{SupplierID: seed.supplierID, Kind: incoming.Receipt, DescriptionKey: "x", Remembered: incoming.Remembered{LedgerAccountID: &seed.revenue}}})
	})
	assert.Error(t, err, "a memory's category is a cost account")
}

func TestSupplierRepo_PaymentTermAndDefaultCategory(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	suppliers := repositories.NewSupplierRepo(gdb)
	_, ctx := newTestTenant()
	var seed incomingSeed

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		sup, err := suppliers.FindByID(ctx, s.supplierID)
		require.NoError(t, err)
		term := 30
		sup.PaymentTermDays, sup.DefaultLedgerAccountID = &term, &s.expense
		require.NoError(t, suppliers.Update(ctx, sup))

		got, err := suppliers.FindByID(ctx, s.supplierID)
		require.NoError(t, err)
		assert.Equal(t, 30, *got.PaymentTermDays)
		assert.Equal(t, s.expense, *got.DefaultLedgerAccountID)

		seed = s
		return nil
	}))
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		got, err := suppliers.FindByID(ctx, seed.supplierID)
		require.NoError(t, err)
		got.DefaultLedgerAccountID = &seed.revenue
		return suppliers.Update(ctx, got)
	})
	assert.ErrorIs(t, err, suppliersDomain.ErrCategoryNotCost)
}
