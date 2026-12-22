//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const standardSeries = workflows.StandardNumberFormat

func seedVATCode(t *testing.T, ctx context.Context, db repositories.VATCodeRepo, tenantID string) string {
	t.Helper()
	codes := []vat.Code{{TenantID: tenantID, Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100, Active: true}}
	require.NoError(t, db.CreateAll(ctx, codes))
	return codes[0].ID
}

func TestInvoiceRepo_DraftRoundTripsThenIssues(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		inv := &invoices.Invoice{
			TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "nl", PaymentTermDays: 14,
			BillTo: invoices.BillTo{Name: "Jan Voorbeeld", City: "Utrecht"}, Reference: "PO-7",
			Lines: []invoices.Line{
				{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: &vatID, VATRateBasisPoints: 2100},
				{Description: "Delivery", QuantityMilli: 1000, UnitPriceMinor: 495, VATCodeID: &vatID, VATRateBasisPoints: 2100},
			},
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.NoError(t, repo.Create(ctx, inv))
		require.NotEmpty(t, inv.ID)

		got, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, "Jan Voorbeeld", got.BillTo.Name)
		require.Len(t, got.Lines, 2)
		assert.Equal(t, "Coffee beans", got.Lines[0].Description)
		assert.Equal(t, int64(2000), got.Lines[0].QuantityMilli)
		assert.Equal(t, int64(2500+495), got.Totals().Net)

		got.Lines = got.Lines[:1]
		n, err := repo.NextNumber(ctx, standardSeries, 2026)
		require.NoError(t, err)
		require.NoError(t, got.Issue(fmt.Sprintf("2026-%04d", n), time.Date(2026, 11, 26, 15, 0, 0, 0, time.UTC)))
		require.NoError(t, got.FixPaymentText("Please pay."))
		require.NoError(t, repo.Update(ctx, got))

		again, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, "2026-0001", again.Number)
		assert.Equal(t, invoices.Issued, again.Status)
		assert.Equal(t, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), *again.DueDate)
		assert.Len(t, again.Lines, 1)
		assert.Equal(t, "Please pay.", again.PaymentText, "kept as issued")
		return nil
	}))
}

// A line copied from an order keeps the amounts it was charged, and a
// line saved again keeps its id (issue #116).
func TestInvoiceRepo_CopiedAmountsAndLineIDsStay(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		copied := invoices.Line{Description: "Product E", QuantityMilli: 5000, VATCodeID: &vatID, VATRateBasisPoints: 900}
		copied.SetCopied(913, 82, false)
		inv := &invoices.Invoice{
			TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "nl", BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines:     []invoices.Line{copied, {Description: "Typed", QuantityMilli: 1000, UnitPriceMinor: 333, VATCodeID: &vatID, VATRateBasisPoints: 900}},
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.NoError(t, repo.Create(ctx, inv))

		got, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		require.Len(t, got.Lines, 2)
		require.True(t, got.Lines[0].Copied())
		assert.Equal(t, int64(913), *got.Lines[0].NetMinor)
		assert.Equal(t, int64(82), *got.Lines[0].VATMinor)
		assert.False(t, got.Lines[1].Copied())
		assert.Equal(t, int64(913+333), got.Totals().Net)
		assert.Equal(t, int64(82+30), got.Totals().VAT)
		ids := []string{got.Lines[0].ID, got.Lines[1].ID}

		got.Lines = append(got.Lines, invoices.Line{Description: "New", QuantityMilli: 1000, UnitPriceMinor: 100})
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		require.Len(t, again.Lines, 3)
		assert.Equal(t, ids, []string{again.Lines[0].ID, again.Lines[1].ID}, "saved again under the same ids")
		assert.NotEmpty(t, again.Lines[2].ID)
		assert.True(t, again.Lines[0].Copied())

		stored, err := repo.AllStored(ctx)
		require.NoError(t, err)
		require.Len(t, stored, 1)
		assert.Equal(t, again.Totals().Gross, stored[0].Totals().Gross, "the duplicate check adds up the same")
		return nil
	}))
}

func TestInvoiceRepo_NumbersCountUpPerYear(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	_, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for _, want := range []int{1, 2, 3} {
			n, err := repo.NextNumber(ctx, standardSeries, 2026)
			require.NoError(t, err)
			assert.Equal(t, want, n)
		}
		n, err := repo.NextNumber(ctx, standardSeries, 2027)
		require.NoError(t, err)
		assert.Equal(t, 1, n, "a new year starts again")

		n, err = repo.NextNumber(ctx, "T{number}", 0)
		require.NoError(t, err)
		assert.Equal(t, 1, n, "each format is its own series")

		peek, err := repo.PeekNumber(ctx, standardSeries, 2026)
		require.NoError(t, err)
		assert.Equal(t, 4, peek)
		peek, err = repo.PeekNumber(ctx, "X{number}", 0)
		require.NoError(t, err)
		assert.Equal(t, 1, peek, "a series not started yet")
		n, err = repo.NextNumber(ctx, standardSeries, 2026)
		require.NoError(t, err)
		assert.Equal(t, 4, n, "peeking takes nothing")
		return nil
	}))
}

func TestInvoiceRepo_ListFiltersAndSearches(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for _, name := range []string{"Jan Voorbeeld", "Crème Supplies"} {
			require.NoError(t, repo.Create(ctx, &invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "en", BillTo: invoices.BillTo{Name: name}, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
		}
		all, err := repo.List(ctx, invoices.Filter{})
		require.NoError(t, err)
		assert.Len(t, all, 2)

		found, err := repo.List(ctx, invoices.Filter{Query: "crème"})
		require.NoError(t, err)
		require.Len(t, found, 1)
		assert.Equal(t, "Crème Supplies", found[0].BillTo.Name)

		issued, err := repo.List(ctx, invoices.Filter{Status: invoices.Issued})
		require.NoError(t, err)
		assert.Empty(t, issued)

		require.NoError(t, repo.Delete(ctx, found[0].ID))
		_, err = repo.Get(ctx, found[0].ID)
		assert.ErrorIs(t, err, invoices.ErrNotFound)
		return nil
	}))
}

func TestInvoiceRepo_TenantsCannotSeeEachOther(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	gdb := newAppRoleDB(t, dsn)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	var id string

	require.NoError(t, tenant.WithTenant(ctxA, gdb, func(ctx context.Context) error {
		inv := &invoices.Invoice{TenantID: tenantA, Status: invoices.Draft, Currency: "EUR", Language: "en", CreatedAt: time.Now(), UpdatedAt: time.Now()}
		err := repo.Create(ctx, inv)
		id = inv.ID
		return err
	}))
	require.NoError(t, tenant.WithTenant(ctxB, gdb, func(ctx context.Context) error {
		_, err := repo.Get(ctx, id)
		assert.ErrorIs(t, err, invoices.ErrNotFound)
		list, err := repo.List(ctx, invoices.Filter{})
		require.NoError(t, err)
		assert.Empty(t, list)
		return nil
	}))
}

func TestInvoiceRepo_PaymentsAndCreditNotes(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		inv := &invoices.Invoice{
			TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "en", PaymentTermDays: 14,
			BillTo:    invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines:     []invoices.Line{{Description: "Consulting", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: &vatID, VATRateBasisPoints: 2100}},
			CreatedAt: day, UpdatedAt: day,
		}
		require.NoError(t, repo.Create(ctx, inv))
		require.NoError(t, inv.Issue("2026-0001", day))
		require.NoError(t, repo.Update(ctx, inv))

		p, err := inv.NewPayment(day, 5000, "transfer", day)
		require.NoError(t, err)
		require.NoError(t, repo.AddPayment(ctx, &p))
		require.NotEmpty(t, p.ID)

		note, err := inv.CreditNote()
		require.NoError(t, err)
		note.CreatedAt, note.UpdatedAt = day, day
		require.NoError(t, repo.Create(ctx, &note))

		got, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		require.Len(t, got.Payments, 1)
		assert.Equal(t, invoices.Payment{ID: p.ID, InvoiceID: inv.ID, PaidOn: day, AmountMinor: 5000, Note: "transfer", CreatedAt: got.Payments[0].CreatedAt}, got.Payments[0])
		assert.Empty(t, got.CreditNotes, "a draft credit note credits nothing yet")

		require.NoError(t, note.Issue("2026-0002", day))
		require.NoError(t, repo.Update(ctx, &note))

		got, err = repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, []invoices.CreditNoteRef{{ID: note.ID, Number: "2026-0002", IssueDate: day, GrossMinor: -12100}}, got.CreditNotes)
		assert.Equal(t, invoices.Settlement{Gross: 12100, Credited: -12100, Paid: 5000, Balance: -5000, State: invoices.StateRefundDue}, got.Settlement(day))

		gotNote, err := repo.Get(ctx, note.ID)
		require.NoError(t, err)
		assert.Equal(t, inv.ID, *gotNote.CreditsInvoiceID)
		assert.Equal(t, "2026-0001", gotNote.CreditsNumber)

		listed, err := repo.List(ctx, invoices.Filter{WithoutCreditNotes: true, Unlimited: true})
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Len(t, listed[0].Payments, 1)
		assert.Len(t, listed[0].CreditNotes, 1)

		// The order's id on the payment goes with it; an import's stays, so
		// a run of the import again does not bring back a payment deleted
		// by hand (#282).
		require.NoError(t, tx(ctx).Exec(`INSERT INTO external_refs (tenant_id, entity, entity_id, source, connection_id, external_id) VALUES
			(?, 'invoice_payment', ?, 'order', '', 'order-282'), (?, 'invoice_payment', ?, 'bookkeeping_import', 'adm-1', 'pay-282')`,
			inv.TenantID, p.ID, inv.TenantID, p.ID).Error)
		require.NoError(t, repo.DeletePayment(ctx, inv.ID, p.ID))
		var sources []string
		require.NoError(t, tx(ctx).Raw(`SELECT source FROM external_refs WHERE entity = 'invoice_payment' AND entity_id = ?`, p.ID).Scan(&sources).Error)
		assert.Equal(t, []string{"bookkeeping_import"}, sources)
		assert.ErrorIs(t, repo.DeletePayment(ctx, inv.ID, p.ID), invoices.ErrPaymentNotFound)
		assert.ErrorIs(t, repo.DeletePayment(ctx, note.ID, p.ID), invoices.ErrPaymentNotFound)
		return nil
	}))
}

func TestInvoiceRepo_ExternalInvoices(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		make := func(number string, external bool) *invoices.Invoice {
			inv := &invoices.Invoice{
				TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "nl", PaymentTermDays: 14,
				BillTo:    invoices.BillTo{Name: "Jan Voorbeeld"},
				Lines:     []invoices.Line{{Description: "Catering", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: &vatID, VATRateBasisPoints: 2100}},
				CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
			}
			if external {
				require.NoError(t, inv.RecordExternal(number, day, nil))
			} else {
				require.NoError(t, inv.Issue(number, day))
			}
			return inv
		}

		own := make("2026-0001", false)
		require.NoError(t, repo.Create(ctx, own))
		ext := make("2026-0001", true)
		ext.File = &invoices.ExternalFile{URL: "local://t/original.pdf", Name: "original.pdf"}
		require.NoError(t, repo.Create(ctx, ext), "an external number may match one of the shop's own")

		got, err := repo.Get(ctx, ext.ID)
		require.NoError(t, err)
		assert.True(t, got.External)
		assert.Equal(t, &invoices.ExternalFile{URL: "local://t/original.pdf", Name: "original.pdf"}, got.File)
		assert.Equal(t, day.AddDate(0, 0, 14), *got.DueDate)

		ownAgain, err := repo.Get(ctx, own.ID)
		require.NoError(t, err)
		assert.False(t, ownAgain.External)
		assert.Nil(t, ownAgain.File)

		yes, no := true, false
		list, err := repo.List(ctx, invoices.Filter{External: &yes})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, ext.ID, list[0].ID)
		list, err = repo.List(ctx, invoices.Filter{External: &no})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, own.ID, list[0].ID)

		got.File = nil
		require.NoError(t, repo.Update(ctx, got))
		got, err = repo.Get(ctx, ext.ID)
		require.NoError(t, err)
		assert.Nil(t, got.File)

		return nil
	}))

	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		again := &invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "nl", PaymentTermDays: 14,
			BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines:  []invoices.Line{{Description: "Catering", QuantityMilli: 1000, UnitPriceMinor: 100, VATCodeID: &vatID, VATRateBasisPoints: 2100}}}
		require.NoError(t, again.RecordExternal("2026-0001", day, nil))
		return repo.Create(ctx, again)
	})
	assert.ErrorIs(t, err, invoices.ErrExternalNumberTaken)
}

func TestInvoiceRepo_ANumberTwoSeriesGiveIsRefused(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()
	issue := func(ctx context.Context, number string) error {
		inv := &invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "en", BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if err := repo.Create(ctx, inv); err != nil {
			return err
		}
		inv.Number, inv.Status = number, invoices.Issued
		day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		inv.IssueDate, inv.DueDate = &day, &day
		return repo.Update(ctx, inv)
	}

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error { return issue(ctx, "A1") }))
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error { return issue(ctx, "A1") })

	assert.ErrorIs(t, err, invoices.ErrNumberTaken, "A{number} and A{number:1} both give A1")
}
