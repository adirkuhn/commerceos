//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	appperiods "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An invoice issued by mistake and seen by nobody is reopened: it is a
// draft again that keeps its number, out of the books and the VAT return
// until it is issued again, under the same number, with no posting
// problem on the way.
func TestInvoiceReopen_Integration_OutOfTheVATReturnUntilReissued(t *testing.T) {
	t.Parallel()
	e := newCreditExternalEnv(t)
	svc := e.svc.WithReopen(appinvoices.Reopen{Facts: e.repo, Locks: repositories.NewPeriodsRepo(e.db)})
	var boxed string
	require.NoError(t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		codes := []vat.Code{{TenantID: tenant.IDFromContext(ctx), Name: "21% box 1a", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true}}
		require.NoError(t, repositories.NewVATCodeRepo(e.db).CreateAll(ctx, codes))
		boxed = codes[0].ID
		return nil
	}))
	draft := func() *invoices.Invoice {
		inv, err := svc.CreateDraft(e.ctx, appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Example Shop B.V."}, IssueDate: &e.day,
			Lines: []appinvoices.LineInput{{Description: "Coffee beans", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &boxed}}})
		require.NoError(t, err)
		return inv
	}
	box1a := func() vatreturn.Amounts {
		var out vatreturn.Amounts
		require.NoError(t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
			rows, err := repositories.NewVATReturnRepo(e.db).Rows(ctx, e.day.AddDate(0, 0, -19), e.day.AddDate(0, 0, 10))
			require.NoError(t, err)
			out = vatreturn.Compute(rows)[vatreturn.Box1a]
			return nil
		}))
		return out
	}
	problems := func() int64 {
		var n int64
		require.NoError(t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
			return tx(ctx).Raw(`SELECT count(*) FROM posting_problems`).Scan(&n).Error
		}))
		return n
	}
	// post is what the journal consumer does with the event, at once.
	post := func(id string) {
		require.NoError(t, e.poster.Sync(e.ctx, posting.SalesInvoice, id))
	}

	inv := draft()
	issued, err := svc.Issue(e.ctx, inv.ID)
	require.NoError(t, err)
	require.Equal(t, "2026-0001", issued.Number)
	post(inv.ID)
	assert.Equal(t, vatreturn.Amounts{Turnover: 1000, VAT: 210}, box1a())
	require.NoError(t, svc.CheckReopen(e.ctx, inv.ID))

	reopened, err := svc.Reopen(e.ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Draft, reopened.Status)
	assert.Equal(t, "2026-0001", reopened.Number)
	post(inv.ID)

	var stored *invoices.Invoice
	require.NoError(t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) (err error) {
		stored, err = e.repo.Get(ctx, inv.ID)
		return err
	}))
	assert.Equal(t, invoices.Draft, stored.Status, "a numbered draft is stored")
	assert.Equal(t, "2026-0001", stored.Number)
	assert.Nil(t, stored.DueDate)
	assert.Empty(t, stored.PaymentText)
	assert.Equal(t, vatreturn.Amounts{}, box1a(), "not in the VAT return while a draft")
	assert.Zero(t, e.sums()[e.roles[ledger.RoleSales]], "its sale is reversed")
	assert.ErrorIs(t, svc.DeleteDraft(e.ctx, inv.ID), invoices.ErrNumberKept)

	_, err = svc.UpdateDraft(e.ctx, inv.ID, appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Example Shop B.V."}, IssueDate: &e.day,
		Lines: []appinvoices.LineInput{{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1000, VATCodeID: &boxed}}})
	require.NoError(t, err)
	again, err := svc.Issue(e.ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, "2026-0001", again.Number, "issued again under its number")
	assert.Equal(t, e.day.AddDate(0, 0, 14), *again.DueDate)
	post(inv.ID)
	assert.Equal(t, vatreturn.Amounts{Turnover: 2000, VAT: 420}, box1a(), "in the VAT return again, as fixed")
	assert.Equal(t, int64(-2000), e.sums()[e.roles[ledger.RoleSales]])

	next, err := svc.Issue(e.ctx, draft().ID)
	require.NoError(t, err)
	assert.Equal(t, "2026-0002", next.Number, "the counter was not touched")
	assert.Zero(t, problems(), "no posting problems")

	// A credit note, even a draft one, keeps it as issued.
	_, err = svc.CreateCreditNote(e.ctx, inv.ID)
	require.NoError(t, err)
	assert.ErrorIs(t, svc.CheckReopen(e.ctx, inv.ID), invoices.ErrReopenCredited)
	assert.Contains(t, e.outbox.Subjects(), events.InvoiceReopened.Subject)
}

// A send of any kind, even one only planned, keeps the invoice as issued.
func TestInvoiceReopen_Integration_ASendKeepsItIssued(t *testing.T) {
	t.Parallel()
	e := newCreditExternalEnv(t)
	var id string
	require.NoError(t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		inv := saleInvoice(t, ctx, e.repo, e.vatID, "2026-0005", false, e.day)
		id = inv.ID
		facts, err := e.repo.ReopenFacts(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, invoices.ReopenFacts{}, facts)
		// An email planned and cancelled before it went.
		require.NoError(t, tx(ctx).Exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, scheduled_for, cancelled_at)
			VALUES (?, ?, 'email', now(), now())`, tenant.IDFromContext(ctx), id).Error)
		facts, err = e.repo.ReopenFacts(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, 1, facts.Sends)
		return nil
	}))
	svc := e.svc.WithReopen(appinvoices.Reopen{Facts: e.repo, Locks: repositories.NewPeriodsRepo(e.db)})
	_, err := svc.Reopen(e.ctx, id)
	assert.ErrorIs(t, err, invoices.ErrReopenSent)
}

// A reopened invoice holds its year open: closing the year is refused,
// naming it, until it is issued again (the VAT return is held the same
// way, through the same query).
func TestInvoiceReopen_Integration_HoldsTheYearOpenUntilReissued(t *testing.T) {
	t.Parallel()
	e := newCreditExternalEnv(t)
	svc := e.svc.WithReopen(appinvoices.Reopen{Facts: e.repo, Locks: repositories.NewPeriodsRepo(e.db)})
	inv, err := svc.CreateDraft(e.ctx, appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Example Shop B.V."}, IssueDate: &e.day,
		Lines: []appinvoices.LineInput{{Description: "Coffee beans", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &e.vatID}}})
	require.NoError(t, err)
	issued, err := svc.Issue(e.ctx, inv.ID)
	require.NoError(t, err)
	e.sync()
	_, err = svc.Reopen(e.ctx, inv.ID)
	require.NoError(t, err)
	e.sync()

	journalRepo, ledgerRepo, periodsRepo := repositories.NewJournalRepo(e.db), repositories.NewLedgerRepo(e.db), repositories.NewPeriodsRepo(e.db)
	nextYear := time.Date(2027, 2, 1, 9, 0, 0, 0, time.UTC)
	periodsSvc := appperiods.NewService(appperiods.Deps{DB: e.db, Store: periodsRepo, Books: repositories.NewBooksStartRepo(e.db),
		Poster: journalapp.NewPoster(journalRepo, ledgerRepo, periodsRepo, e.outbox), Entries: journalRepo, Chart: ledgerRepo, Outbox: e.outbox,
		Reopened: e.repo, Now: func() time.Time { return nextYear }})
	ctx := tenant.WithRole(e.ctx, tenant.RoleCustomerOwner)
	ov, err := periodsSvc.Overview(ctx)
	require.NoError(t, err)
	var year string
	for _, y := range ov.Years {
		if !e.day.Before(y.Start) && !e.day.After(y.End) {
			year = y.ID
		}
	}
	require.NotEmpty(t, year)

	_, err = periodsSvc.Close(ctx, year)
	require.ErrorIs(t, err, periods.ErrHasReopenedInvoice)
	assert.Contains(t, err.Error(), issued.Number)
	require.NoError(t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		got, err := e.repo.KeptNumbersBetween(ctx, e.day.AddDate(0, 0, 1), e.day.AddDate(0, 1, 0))
		require.NoError(t, err)
		assert.Empty(t, got, "only the invoices dated in the days asked")
		return nil
	}))

	_, err = svc.Issue(e.ctx, inv.ID)
	require.NoError(t, err)
	e.sync()
	_, err = periodsSvc.Close(ctx, year)
	assert.NoError(t, err, "issued again, the year closes")
}

// A reopen and a payment of one invoice at the same time take turns on
// its row: exactly one goes through, the other is refused, and the
// invoice is either a draft without payments or issued with one.
func TestInvoiceReopen_Integration_RacesAPaymentOneWins(t *testing.T) {
	t.Parallel()
	e := newCreditExternalEnv(t)
	svc := e.svc.WithReopen(appinvoices.Reopen{Facts: e.repo, Locks: repositories.NewPeriodsRepo(e.db)})
	inv, err := svc.CreateDraft(e.ctx, appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Example Shop B.V."}, IssueDate: &e.day,
		Lines: []appinvoices.LineInput{{Description: "Coffee beans", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &e.vatID}}})
	require.NoError(t, err)
	_, err = svc.Issue(e.ctx, inv.ID)
	require.NoError(t, err)

	// Hold the row so both start before either can go on.
	locked, release, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		held <- tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
			if _, err := e.repo.GetForUpdate(ctx, inv.ID); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	results := make(chan error, 2)
	go func() { _, err := svc.Reopen(e.ctx, inv.ID); results <- err }()
	go func() {
		_, err := svc.RecordPayment(e.ctx, inv.ID, appinvoices.PaymentInput{PaidOn: e.day, AmountMinor: 1210})
		results <- err
	}()
	time.Sleep(300 * time.Millisecond)
	close(release)
	require.NoError(t, <-held)
	first, second := <-results, <-results

	var won, refused int
	for _, err := range []error{first, second} {
		switch {
		case err == nil:
			won++
		case errors.Is(err, invoices.ErrNotIssued), errors.Is(err, invoices.ErrReopenPaid):
			refused++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	assert.Equal(t, 1, won, "exactly one wins")
	assert.Equal(t, 1, refused, "the other is refused")
	require.NoError(t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		got, err := e.repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		if got.Status == invoices.Draft {
			assert.Empty(t, got.Payments, "a reopened invoice has no payment")
		} else {
			assert.Len(t, got.Payments, 1)
		}
		return nil
	}))
}
