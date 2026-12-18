//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcf "github.com/adirkuhn/commerceos/application/customfields"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	cf "github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// Runs as commerceos_app so RLS applies, like production: definitions and
// values per shop, values in their type's column, fixed on an issued
// invoice and gone with their record.
func TestCustomFields_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewCustomFieldRepo(db)
	invoiceRepo := repositories.NewInvoiceRepo(db)
	tenantA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	ownerA := tenant.WithRole(ctxA, tenant.RoleCustomerOwner)
	svc := appcf.NewService(db, repo, &eventrecordtest.Outbox{})
	inA := func(fn func(ctx context.Context) error) error { return tenant.WithTenant(ctxA, db, fn) }
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

	po, err := svc.Create(ownerA, cf.Input{Entity: cf.Invoice, Key: "po_number", Labels: cf.Labels{"en": "PO number", "nl": "Inkoopnummer"},
		Type: cf.Text, Required: true, ShowOnPDF: true})
	require.NoError(t, err)
	pallets, err := svc.Create(ownerA, cf.Input{Entity: cf.Invoice, Key: "pallets", Labels: cf.Labels{"en": "Pallets"}, Type: cf.Number, ShowOnPDF: true})
	require.NoError(t, err)
	due, err := svc.Create(ownerA, cf.Input{Entity: cf.Invoice, Key: "delivered_on", Labels: cf.Labels{"en": "Delivered on"}, Type: cf.Date})
	require.NoError(t, err)
	region, err := svc.Create(ownerA, cf.Input{Entity: cf.Invoice, Key: "region", Labels: cf.Labels{"en": "Region"}, Type: cf.Select,
		Options: []cf.Option{{Key: "north", Labels: cf.Labels{"en": "North", "nl": "Noord"}}, {Key: "south", Labels: cf.Labels{"en": "South"}}}})
	require.NoError(t, err)
	_, err = svc.Create(ownerA, cf.Input{Entity: cf.Invoice, Key: "po_number", Labels: cf.Labels{"en": "Again"}, Type: cf.Text})
	assert.ErrorIs(t, err, cf.ErrKeyTaken)
	_, err = svc.Create(tenant.WithRole(ctxB, tenant.RoleCustomerOwner),
		cf.Input{Entity: cf.Invoice, Key: "po_number", Labels: cf.Labels{"en": "PO"}, Type: cf.Text})
	require.NoError(t, err, "another shop may use the same key")

	var inv *invoices.Invoice
	require.NoError(t, inA(func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(db), tenantA)
		inv = &invoices.Invoice{TenantID: tenantA, Status: invoices.Draft, Currency: "EUR", Language: "nl", BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines:     []invoices.Line{{Description: "Coffee", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &vatID, VATRateBasisPoints: 2100}},
			CreatedAt: day, UpdatedAt: day}
		return invoiceRepo.Create(ctx, inv)
	}))

	// Required fields hold the invoice back until filled in.
	err = inA(func(ctx context.Context) error { return appcf.NewRequired(repo).Check(ctx, cf.Invoice, inv.ID, "nl") })
	assert.ErrorIs(t, err, cf.ErrRequiredMissing)

	vals, err := svc.SetValues(ctxA, cf.Invoice, inv.ID, map[string]string{po.ID: "PO-2026-17", pallets.ID: "2,50", due.ID: "2026-12-01", region.ID: "north"})
	require.NoError(t, err)
	got := map[string]string{}
	for _, v := range vals {
		got[v.DefinitionID] = v.String()
	}
	assert.Equal(t, map[string]string{po.ID: "PO-2026-17", pallets.ID: "2.5", due.ID: "2026-12-01", region.ID: "north"}, got, "each in its own column, read back")
	require.NoError(t, inA(func(ctx context.Context) error { return appcf.NewRequired(repo).Check(ctx, cf.Invoice, inv.ID, "nl") }))

	// A select field keeps the options records picked; the type stays.
	_, err = svc.Update(ownerA, region.ID, cf.Input{Labels: cf.Labels{"en": "Region"}, Type: cf.Select,
		Options: []cf.Option{{Key: "south", Labels: cf.Labels{"en": "South"}}}})
	assert.ErrorIs(t, err, cf.ErrOptionInUse)
	_, err = svc.Update(ownerA, pallets.ID, cf.Input{Labels: cf.Labels{"en": "Pallets"}, Type: cf.Text})
	assert.ErrorIs(t, err, cf.ErrTypeFixed)
	err = inA(func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		return tx.Exec("UPDATE custom_field_definitions SET type = 'text' WHERE id = ?", pallets.ID).Error
	})
	require.Error(t, err, "the database keeps the type too")
	assert.Contains(t, err.Error(), "keeps its type")

	// The database keeps a value in its type's column.
	err = inA(func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		return tx.Exec("UPDATE custom_field_values SET value_number = NULL, value_text = 'x' WHERE definition_id = ?", pallets.ID).Error
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "keeps its value in its own column")

	// The PDF prints the marked fields in the invoice's language.
	require.NoError(t, inA(func(ctx context.Context) error {
		printed, err := appcf.NewPrinter(repo).Printed(ctx, cf.Invoice, inv.ID, "nl")
		require.NoError(t, err)
		assert.Equal(t, []documents.Field{{Label: "Inkoopnummer", Value: "PO-2026-17"}, {Label: "Pallets", Value: "2.5"}}, printed)
		return nil
	}))

	// Another shop sees neither the fields nor the values.
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		defs, err := repo.ListDefinitions(ctx, nil)
		require.NoError(t, err)
		assert.Len(t, defs, 1)
		vals, err := repo.Values(ctx, cf.Invoice, inv.ID)
		require.NoError(t, err)
		assert.Empty(t, vals)
		state, err := repo.EntityState(ctx, cf.Invoice, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, cf.StateMissing, state, "another shop's invoice is not there")
		return nil
	}))
	_, err = svc.SetValues(ctxB, cf.Invoice, inv.ID, map[string]string{po.ID: "x"})
	assert.ErrorIs(t, err, cf.ErrRecordMissing)

	// Issued: the values are fixed, past the use case too.
	require.NoError(t, inA(func(ctx context.Context) error {
		got, err := invoiceRepo.Get(ctx, inv.ID)
		require.NoError(t, err)
		require.NoError(t, got.Issue("2026-0001", day))
		return invoiceRepo.Update(ctx, got)
	}))
	_, err = svc.SetValues(ctxA, cf.Invoice, inv.ID, map[string]string{po.ID: "PO-changed"})
	assert.ErrorIs(t, err, cf.ErrFixed)
	err = inA(func(ctx context.Context) error {
		return repo.SetValues(ctx, inv.ID, []string{po.ID}, nil)
	})
	assert.ErrorIs(t, err, cf.ErrFixed, "the database refuses clearing one")

	// A value for a record that does not exist is refused.
	err = inA(func(ctx context.Context) error {
		text := "x"
		return repo.SetValues(ctx, "00000000-0000-4000-8000-000000000001", []string{po.ID}, []cf.Value{{DefinitionID: po.ID, Text: &text}})
	})
	assert.ErrorIs(t, err, cf.ErrRecordMissing)

	// A deleted draft takes its values with it.
	var draft *invoices.Invoice
	require.NoError(t, inA(func(ctx context.Context) error {
		draft = &invoices.Invoice{TenantID: tenantA, Status: invoices.Draft, Currency: "EUR", Language: "en", BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			CreatedAt: day, UpdatedAt: day}
		return invoiceRepo.Create(ctx, draft)
	}))
	_, err = svc.SetValues(ctxA, cf.Invoice, draft.ID, map[string]string{po.ID: "PO-9"})
	require.NoError(t, err)
	require.NoError(t, inA(func(ctx context.Context) error { return invoiceRepo.Delete(ctx, draft.ID) }))
	require.NoError(t, inA(func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		var n int64
		require.NoError(t, tx.Raw("SELECT count(*) FROM custom_field_values WHERE entity_id = ?", draft.ID).Scan(&n).Error)
		assert.Zero(t, n)
		return nil
	}))

	// Search finds records by their text values.
	require.NoError(t, inA(func(ctx context.Context) error {
		ids, err := repo.SearchText(ctx, cf.Invoice, "2026-17", 10)
		require.NoError(t, err)
		assert.Equal(t, []string{inv.ID}, ids)
		return nil
	}))
}
