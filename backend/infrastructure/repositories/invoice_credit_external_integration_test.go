//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// creditExternalEnv is a shop with books whose imported invoice is
// credited here.
type creditExternalEnv struct {
	t      *testing.T
	db     *gorm.DB
	ctx    context.Context
	svc    *appinvoices.Service
	poster *postingapp.Service
	repo   *repositories.InvoiceRepo
	roles  map[ledger.Role]string
	outbox *eventrecordtest.Outbox
	vatID  string
	day    time.Time
}

func newCreditExternalEnv(t *testing.T) *creditExternalEnv {
	t.Helper()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	journalRepo, ledgerRepo, setups := repositories.NewJournalRepo(gdb), repositories.NewLedgerRepo(gdb), repositories.NewLedgerSetupRepo(gdb)
	settingsRepo, invRepo, bankRepo := repositories.NewTenantSettingsRepo(gdb), repositories.NewInvoiceRepo(gdb), repositories.NewBankingRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	e := &creditExternalEnv{t: t, db: gdb, ctx: ctx, repo: invRepo, roles: map[ledger.Role]string{}, outbox: outbox, day: day}
	e.poster = postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: invRepo,
		Documents: repositories.NewIncomingDocumentRepo(gdb), Bank: bankRepo, Matches: bankRepo, Outbox: outbox,
	})
	vatRepo := repositories.NewVATCodeRepo(gdb)
	e.svc = appinvoices.NewService(gdb, invRepo, repositories.NewCustomerRepo(gdb), nil, vatRepo, settingsRepo, outbox).
		WithClock(func() time.Time { return day.AddDate(0, 0, 5) })
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		for _, a := range plan {
			e.roles[a.Role] = a.ID
		}
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: day.AddDate(0, -1, 0)}))
		e.vatID = seedVATCode(t, ctx, *vatRepo, tid)
		return nil
	}))
	return e
}

// imported records an external invoice of 12.10 (10.00 + 2.10 VAT).
func (e *creditExternalEnv) imported(number string, paid ...int64) *invoices.Invoice {
	var inv *invoices.Invoice
	require.NoError(e.t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		inv = saleInvoice(e.t, ctx, e.repo, e.vatID, number, true, e.day, paid...)
		return nil
	}))
	return inv
}

// sync books everything and requires no problems.
func (e *creditExternalEnv) sync() {
	n, err := e.poster.SyncAll(e.ctx, false)
	require.NoError(e.t, err)
	require.Zero(e.t, n, "no posting problems")
}

// entry is the latest journal entry of source id, as account -> amount.
func (e *creditExternalEnv) entry(t posting.SourceType, id string) map[string]int64 {
	out := map[string]int64{}
	require.NoError(e.t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		got, err := repositories.NewJournalRepo(e.db).LatestBySource(ctx, string(t), id)
		require.NoError(e.t, err)
		require.NotNil(e.t, got, "booked")
		var sum int64
		for _, l := range got.Lines {
			out[l.AccountID] += l.AmountMinor
			sum += l.AmountMinor
		}
		assert.Zero(e.t, sum, "the entry balances")
		return nil
	}))
	return out
}

// sums is every account's balance over the whole journal; each entry is
// checked to balance on its own.
func (e *creditExternalEnv) sums() map[string]int64 {
	out := map[string]int64{}
	require.NoError(e.t, tenant.WithTenant(e.ctx, e.db, func(ctx context.Context) error {
		var unbalanced int64
		require.NoError(e.t, tx(ctx).Raw(`SELECT count(*) FROM (SELECT entry_id FROM journal_lines GROUP BY entry_id HAVING sum(amount_minor) <> 0) u`).
			Scan(&unbalanced).Error)
		assert.Zero(e.t, unbalanced, "every entry balances")
		var rows []struct {
			AccountID string
			Sum       int64
		}
		require.NoError(e.t, tx(ctx).Raw(`SELECT ledger_account_id AS account_id, sum(amount_minor) AS sum FROM journal_lines GROUP BY ledger_account_id`).
			Scan(&rows).Error)
		for _, r := range rows {
			out[r.AccountID] = r.Sum
		}
		return nil
	}))
	return out
}

// A paid imported invoice, refunded: the credit note is the shop's own,
// numbered in its series, and reverses the revenue and the VAT; the
// customer is owed the money until the refund is paid. The imported
// invoice keeps its own number and booking.
func TestCreditExternal_Integration_PaidInvoiceRefunded(t *testing.T) {
	t.Parallel()
	e := newCreditExternalEnv(t)
	inv := e.imported("OLD-2026-17", 1210)
	e.sync()
	sale := e.entry(posting.SalesInvoice, inv.ID)
	revenue := ""
	for acc, amount := range sale {
		if amount == -1000 {
			revenue = acc
		}
	}
	require.NotEmpty(t, revenue, "the sale's revenue account")

	note, err := e.svc.CreateCreditNote(e.ctx, inv.ID)
	require.NoError(t, err)
	note, err = e.svc.Issue(e.ctx, note.ID)
	require.NoError(t, err)
	assert.Regexp(t, `^\d{4}-\d{4}$`, note.Number, "numbered in the shop's own series")
	assert.False(t, note.External)
	e.sync()

	credit := e.entry(posting.SalesInvoice, note.ID)
	assert.Equal(t, int64(-1210), credit[e.roles[ledger.RoleDebtors]], "the customer is owed the money")
	assert.Equal(t, int64(1000), credit[revenue], "revenue reversed")
	assert.Equal(t, int64(210), credit[e.roles[ledger.RoleVATPayable]], "VAT reversed")
	assert.Equal(t, sale, e.entry(posting.SalesInvoice, inv.ID), "the imported invoice's booking stays")

	got, err := e.svc.Get(e.ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.StateRefundDue, got.Settlement(e.day).State)
	assert.True(t, got.External)
	assert.Equal(t, "OLD-2026-17", got.Number)

	got, err = e.svc.RecordPayment(e.ctx, inv.ID, appinvoices.PaymentInput{PaidOn: e.day.AddDate(0, 0, 5), AmountMinor: -1210, Note: "refund"})
	require.NoError(t, err)
	assert.Equal(t, invoices.StatePaid, got.Settlement(e.day).State)
	e.sync()

	sums := e.sums()
	assert.Zero(t, sums[e.roles[ledger.RoleDebtors]], "nothing owed either way")
	assert.Zero(t, sums[revenue], "no sale left")
	assert.Zero(t, sums[e.roles[ledger.RoleVATPayable]], "no VAT left")
}

// Part of an unpaid imported invoice is credited: half the revenue and
// half the VAT go back, the customer owes the rest.
func TestCreditExternal_Integration_InPart(t *testing.T) {
	t.Parallel()
	e := newCreditExternalEnv(t)
	inv := e.imported("OLD-2026-18")
	note, err := e.svc.CreateCreditNote(e.ctx, inv.ID)
	require.NoError(t, err)
	_, err = e.svc.UpdateDraft(e.ctx, note.ID, appinvoices.DraftInput{Lines: []appinvoices.LineInput{
		{Description: "Coffee beans, half returned", QuantityMilli: -500, UnitPriceMinor: 1000, VATCodeID: &e.vatID},
	}})
	require.NoError(t, err)
	_, err = e.svc.Issue(e.ctx, note.ID)
	require.NoError(t, err)
	e.sync()

	sums := e.sums()
	assert.Equal(t, int64(605), sums[e.roles[ledger.RoleDebtors]], "half is still owed")
	assert.Equal(t, int64(-105), sums[e.roles[ledger.RoleVATPayable]], "half the VAT is due")
	got, err := e.svc.Get(e.ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(605), got.Settlement(e.day).Balance)
}

// An imported invoice with a credit note, even a draft one, is no longer
// changed or deleted.
func TestCreditExternal_Integration_NotDeletedOnceCredited(t *testing.T) {
	t.Parallel()
	e := newCreditExternalEnv(t)
	inv := e.imported("OLD-2026-19")
	note, err := e.svc.CreateCreditNote(e.ctx, inv.ID)
	require.NoError(t, err)

	assert.ErrorIs(t, e.svc.DeleteExternal(e.ctx, inv.ID), invoices.ErrExternalCredited, "a draft credit note holds on to it")

	_, err = e.svc.Issue(e.ctx, note.ID)
	require.NoError(t, err)
	assert.ErrorIs(t, e.svc.DeleteExternal(e.ctx, inv.ID), invoices.ErrExternalCredited)
	_, err = e.svc.Get(e.ctx, inv.ID)
	assert.NoError(t, err)
}
