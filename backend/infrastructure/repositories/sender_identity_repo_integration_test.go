//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

var integrationPNG = []byte("\x89PNG\r\n\x1a\nlogo")

func newIdentity(t *testing.T, tenantID, name string, in senders.Input) *senders.Identity {
	t.Helper()
	in.TradingName = name
	i, err := senders.New(tenantID, in, time.Now().UTC().Truncate(time.Microsecond))
	require.NoError(t, err)
	return i
}

// Runs as commerceos_app so RLS applies, like production.
func TestSenderIdentityRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewSenderIdentityRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	full := newIdentity(t, tenantA, "Example Outlet", senders.Input{LegalName: "Example Outlet B.V.", VATNumber: "NL123456782B01",
		ChamberOfCommerce: "12345678", Address: senders.Address{Street: "Voorbeeldstraat", HouseNumber: "2", PostalCode: "1234 AB", City: "Utrecht", Country: "NL"},
		Email: "outlet@example.com", ReplyTo: "help@example.com", Phone: "+31 20 123 4567", Website: "example.com",
		IBAN: "NL91ABNA0417164300", BIC: "ABNANL2A", BankAccountName: "Example Shop B.V.", Logo: &senders.Logo{Data: integrationPNG}})
	bare := newIdentity(t, tenantA, "Example Market", senders.Input{})
	other := newIdentity(t, tenantB, "Example Outlet", senders.Input{})
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	inA(func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, full))
		return repo.Create(ctx, bare)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return repo.Create(ctx, other) }),
		"another shop may use the same trading name")

	inA(func(ctx context.Context) error {
		list, err := repo.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 2, "the other shop's identity is invisible")
		assert.Equal(t, []string{"Example Market", "Example Outlet"}, []string{list[0].TradingName, list[1].TradingName}, "by trading name")

		got, err := repo.Get(ctx, full.ID)
		require.NoError(t, err)
		assert.Equal(t, full.Input, got.Input, "every detail and the logo round-trip")
		assert.Equal(t, "image/png", got.Logo.ContentType)

		empty, err := repo.Get(ctx, bare.ID)
		require.NoError(t, err)
		assert.Equal(t, senders.Input{TradingName: "Example Market"}, empty.Input, "empty details are stored as NULL and read back empty")

		_, err = repo.Get(ctx, other.ID)
		assert.ErrorIs(t, err, senders.ErrNotFound)
		return nil
	})

	// Trading names are unique among identities in use, case aside.
	err := tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return repo.Create(ctx, newIdentity(t, tenantA, "EXAMPLE OUTLET", senders.Input{}))
	})
	assert.ErrorIs(t, err, senders.ErrNameTaken)
	inA(func(ctx context.Context) error {
		got, err := repo.Get(ctx, full.ID)
		require.NoError(t, err)
		got.Archive(time.Now().UTC())
		require.NoError(t, repo.Update(ctx, got))
		return repo.Create(ctx, newIdentity(t, tenantA, "example outlet", senders.Input{}))
	})
	err = tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		got, err := repo.Get(ctx, full.ID)
		require.NoError(t, err)
		got.Restore(time.Now().UTC())
		return repo.Update(ctx, got)
	})
	assert.ErrorIs(t, err, senders.ErrNameTaken, "an archived identity's name was taken meanwhile")

	// Update replaces every detail, NULLs included.
	inA(func(ctx context.Context) error {
		got, err := repo.Get(ctx, bare.ID)
		require.NoError(t, err)
		require.NoError(t, got.Revise(senders.Input{TradingName: "Example Market", Address: senders.Address{City: "Rotterdam"}, Email: "market@example.com"},
			time.Now().UTC()))
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.Get(ctx, bare.ID)
		require.NoError(t, err)
		assert.Equal(t, "Rotterdam", again.Address.City)
		assert.Equal(t, "market@example.com", again.Email)

		require.NoError(t, again.Revise(senders.Input{TradingName: "Example Market"}, time.Now().UTC()))
		require.NoError(t, repo.Update(ctx, again))
		cleared, err := repo.Get(ctx, bare.ID)
		require.NoError(t, err)
		assert.Equal(t, senders.Input{TradingName: "Example Market"}, cleared.Input)
		return nil
	})
}

// Documents and workflows keep their sender identity: the shop's own
// only, never deleted under them, and fixed on an issued invoice.
func TestSenderIdentity_Integration_picks(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	identities := repositories.NewSenderIdentityRepo(db)
	invoiceRepo := repositories.NewInvoiceRepo(db)
	quoteRepo := repositories.NewQuoteRepo(db)
	workflowRepo := repositories.NewWorkflowRepo(db)
	orderRepo := repositories.NewSalesOrderRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	outlet := newIdentity(t, tenantA, "Example Outlet", senders.Input{})
	market := newIdentity(t, tenantA, "Example Market", senders.Input{})
	foreign := newIdentity(t, tenantB, "Example Outlet", senders.Input{})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return identities.Create(ctx, foreign) }))
	_, warehouseID := seedProductSKUWarehouse(t, superDB, ctxA)
	inA := func(fn func(ctx context.Context) error) error { return tenant.WithTenant(ctxA, db, fn) }
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

	var inv *invoices.Invoice
	require.NoError(t, inA(func(ctx context.Context) error {
		require.NoError(t, identities.Create(ctx, outlet))
		require.NoError(t, identities.Create(ctx, market))

		w := workflows.Standard(tenantA)
		w.IsDefault, w.SenderIdentityID, w.CreatedAt, w.UpdatedAt = true, &outlet.ID, day, day
		require.NoError(t, workflowRepo.Create(ctx, &w))
		gotW, err := workflowRepo.Get(ctx, w.ID)
		require.NoError(t, err)
		assert.Equal(t, &outlet.ID, gotW.SenderIdentityID)
		gotW.SenderIdentityID = &market.ID
		require.NoError(t, workflowRepo.Update(ctx, gotW))
		gotW, err = workflowRepo.Get(ctx, w.ID)
		require.NoError(t, err)
		assert.Equal(t, &market.ID, gotW.SenderIdentityID)

		q := newQuote(t, tenantA, "Catering")
		q.SenderIdentityID = &outlet.ID
		require.NoError(t, quoteRepo.Create(ctx, q))
		gotQ, err := quoteRepo.FindByID(ctx, q.ID)
		require.NoError(t, err)
		assert.Equal(t, &outlet.ID, gotQ.SenderIdentityID)
		gotQ.SenderIdentityID = nil
		require.NoError(t, quoteRepo.Update(ctx, gotQ))
		gotQ, err = quoteRepo.FindByID(ctx, q.ID)
		require.NoError(t, err)
		assert.Nil(t, gotQ.SenderIdentityID)

		order := omsDomain.SalesOrder{TenantID: tenantA, WarehouseID: warehouseID, Status: omsDomain.SalesOrderStatusProcessing, CurrencyCode: "EUR",
			OccurredAt: day, CreatedAt: day, UpdatedAt: day, SenderIdentityID: &market.ID}
		require.NoError(t, orderRepo.Create(ctx, &order))
		gotO, err := orderRepo.FindByID(ctx, order.ID)
		require.NoError(t, err)
		assert.Equal(t, &market.ID, gotO.SenderIdentityID)
		require.NoError(t, orderRepo.Update(ctx, order.ID, map[string]any{"sender_identity_id": &outlet.ID}))
		gotO, err = orderRepo.FindByID(ctx, order.ID)
		require.NoError(t, err)
		assert.Equal(t, &outlet.ID, gotO.SenderIdentityID)

		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(db), tenantA)
		inv = &invoices.Invoice{TenantID: tenantA, Status: invoices.Draft, Currency: "EUR", Language: "en", BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines:            []invoices.Line{{Description: "Coffee", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &vatID, VATRateBasisPoints: 2100}},
			SenderIdentityID: &outlet.ID, CreatedAt: day, UpdatedAt: day}
		require.NoError(t, invoiceRepo.Create(ctx, inv))
		inv.SenderIdentityID = &market.ID
		require.NoError(t, invoiceRepo.Update(ctx, inv), "a draft may change sender")
		got, err := invoiceRepo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, &market.ID, got.SenderIdentityID)
		return nil
	}))

	// Another shop's identity cannot be picked.
	err := inA(func(ctx context.Context) error {
		inv.SenderIdentityID = &foreign.ID
		return invoiceRepo.Update(ctx, inv)
	})
	assert.ErrorIs(t, err, senders.ErrNotFound)
	err = inA(func(ctx context.Context) error {
		q := newQuote(t, tenantA, "Other")
		q.SenderIdentityID = &foreign.ID
		return quoteRepo.Create(ctx, q)
	})
	assert.ErrorIs(t, err, senders.ErrNotFound)

	// Issuing fixes it: the database refuses a later change, even past the
	// use case.
	require.NoError(t, inA(func(ctx context.Context) error {
		got, err := invoiceRepo.Get(ctx, inv.ID)
		require.NoError(t, err)
		require.NoError(t, got.Issue("2026-0001", day))
		require.NoError(t, invoiceRepo.Update(ctx, got))
		inv = got
		return nil
	}))
	err = inA(func(ctx context.Context) error {
		inv.SenderIdentityID = &outlet.ID
		return invoiceRepo.Update(ctx, inv)
	})
	assert.ErrorIs(t, err, senders.ErrFixed)

	// An identity in use is never deleted from under its documents.
	err = inA(func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		return tx.Exec("DELETE FROM sender_identities WHERE id = ?", market.ID).Error
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sender_identity_fkey")

	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		list, err := identities.List(ctx)
		require.NoError(t, err)
		assert.Len(t, list, 1)
		return nil
	}))
}
