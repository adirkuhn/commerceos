//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A reading's other lines are kept on the recognition until the user
// chooses; whether a line's VAT is self-assessed is read from its code.
func TestIncomingRecognition_KeepsTheLineChoice(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, gdb)
		var rc string
		require.NoError(t, gdb.WithContext(ctx).Raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points, boxes)
			VALUES (?, 'EU 21%', 'purchase', 2100, '["4b","5b"]') RETURNING id`, tenantID).Scan(&rc).Error)
		now := time.Now().UTC().Truncate(time.Second)
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))

		rec := incoming.NewRecognition(*d, now)
		rec.Status, rec.ReadAt = incoming.ReadDone, &now
		require.NoError(t, repo.SaveRecognition(ctx, rec))
		got, err := repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		assert.Nil(t, got.LineChoice)

		choice := &incoming.LineChoice{
			Lines: []incoming.Line{
				{Description: "Paper", QuantityMilli: 2000, UnitPriceMinor: 1210, VATCodeID: &s.vatID, VATRateBasisPoints: 2100, LedgerAccountID: &s.expense},
				{Description: "From the EU", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &rc, VATRateBasisPoints: 2100, SelfAssessed: true},
				{Description: "No code", QuantityMilli: 1000, UnitPriceMinor: 100},
			},
			LineOrigins:      []incoming.LineOrigin{{Source: "ocr", Category: incoming.FromEarlier, DocumentID: d.ID}, {Source: "ocr"}, {Source: "ocr"}},
			PricesIncludeTax: true,
			Marks:            map[incoming.Field]incoming.Mark{incoming.FieldLines: incoming.MarkRead, incoming.FieldPrices: incoming.MarkUnsure},
			Origins:          map[incoming.Field]incoming.Origin{incoming.FieldPrices: {Source: "ocr", Reason: incoming.ReasonTotals}},
		}
		rec.LineChoice = choice
		require.NoError(t, repo.SaveRecognition(ctx, rec))

		got, err = repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		require.NotNil(t, got.LineChoice)
		assert.Equal(t, choice, got.LineChoice)

		rec.LineChoice = nil
		require.NoError(t, repo.SaveRecognition(ctx, rec))
		got, err = repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		assert.Nil(t, got.LineChoice, "a choice made is gone")
		return nil
	}))
}

// Migration 20261214180000 adds the line_choice column; down drops it.
func TestMigrationIncomingLineChoice_Integration(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	has := func() bool {
		var n int
		require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'incoming_recognitions' AND column_name = 'line_choice'`).Scan(&n).Error)
		return n == 1
	}
	assert.True(t, has())
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 20261214150000, goose.WithAllowMissing()))
	assert.False(t, has())
	require.NoError(t, goose.Up(sqlDB, migrationsDir, goose.WithAllowMissing()))
	assert.True(t, has())
}

// Deleting a draft takes its recognition, choice included, along.
func TestIncomingRecognition_GoesWithItsDocument(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		now := time.Now().UTC().Truncate(time.Second)
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))
		rec := incoming.NewRecognition(*d, now)
		rec.Status, rec.ReadAt = incoming.ReadDone, &now
		rec.LineChoice = &incoming.LineChoice{Lines: []incoming.Line{{Description: "Paper", QuantityMilli: 1000, UnitPriceMinor: 100}}}
		require.NoError(t, repo.SaveRecognition(ctx, rec))

		require.NoError(t, repo.Delete(ctx, d.ID))

		var n int64
		require.NoError(t, gdb.WithContext(ctx).Raw(`SELECT count(*) FROM incoming_recognitions WHERE document_id = ?`, d.ID).Scan(&n).Error)
		assert.Zero(t, n)
		return nil
	}))
}

// #180: how often a document was sent to the AI connection is kept, so
// reading it again can stop at incoming.MaxAIReads.
func TestIncomingRecognition_KeepsTheAIReads(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		now := time.Now().UTC().Truncate(time.Second)
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))

		rec := incoming.NewRecognition(*d, now)
		require.NoError(t, repo.SaveRecognition(ctx, rec))
		got, err := repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		assert.Zero(t, got.AIReads)

		rec.AIReads = 2
		require.NoError(t, repo.SaveRecognition(ctx, rec))
		got, err = repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		assert.Equal(t, 2, got.AIReads)
		return nil
	}))
}
