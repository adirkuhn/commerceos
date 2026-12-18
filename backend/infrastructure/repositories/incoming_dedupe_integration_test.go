//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func sha(c byte) string { return strings.Repeat(string(c), 64) }

// bookedIncoming stores a booked purchase invoice of the seed's supplier
// (net price, 21%), with a file of hash and the payments.
func bookedIncoming(t *testing.T, ctx context.Context, repo *repositories.IncomingDocumentRepo, s incomingSeed, ref string, price int64, day time.Time,
	hash string, paid ...int64) *incoming.Document {
	t.Helper()
	d, err := incoming.New(tenant.IDFromContext(ctx), incoming.PurchaseInvoice, "EUR", day)
	require.NoError(t, err)
	require.NoError(t, d.Revise(incoming.Input{SupplierID: &s.supplierID, Reference: ref, DocumentDate: &day, Currency: "EUR",
		Lines: []incoming.Line{{Description: "Paper", QuantityMilli: 1000, UnitPriceMinor: price, VATCodeID: &s.vatID,
			VATRateBasisPoints: 2100, LedgerAccountID: &s.expense}}}, day))
	require.NoError(t, repo.Create(ctx, d))
	require.NoError(t, d.Book(day))
	require.NoError(t, repo.Update(ctx, d))
	if hash != "" {
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: d.ID, FileName: ref + ".pdf", ContentType: "application/pdf",
			SizeBytes: 10, SHA256: hash, URL: "mem://" + ref, CreatedAt: day}))
	}
	for _, p := range paid {
		pay := incoming.Payment{DocumentID: d.ID, PaidOn: day, AmountMinor: p, CreatedAt: day}
		require.NoError(t, repo.AddPayment(ctx, &pay))
	}
	got, err := repo.Get(ctx, d.ID)
	require.NoError(t, err)
	return got
}

func TestIncomingDedupe_CandidatesAndSources(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		a := bookedIncoming(t, ctx, repo, s, "F-1", 1000, day, sha('a'), 500)
		b, err := incoming.New(tid, incoming.Receipt, "EUR", day)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, b))
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: b.ID, FileName: "b.png", ContentType: "image/png",
			SizeBytes: 3, SHA256: sha('b'), URL: "mem://b", CreatedAt: day}))
		require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id)
			VALUES (?, 'adm', 'purchase', '77', ?)`, tid, a.ID).Error)
		require.NoError(t, repositories.NewPartyRepo(db).Add(ctx, []dedupe.Ref{{Entity: incoming.RefEntity, EntityID: b.ID,
			Source: incoming.SourceEmail, ExternalID: "k:" + sha('b')}}))

		got, err := repo.DedupeCandidates(ctx, []string{sha('b')}, nil)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, b.ID, got[0].ID)
		assert.Equal(t, []incoming.SourceRef{{Source: incoming.SourceEmail, ExternalID: "k:" + sha('b')}}, got[0].Sources)

		got, err = repo.DedupeCandidates(ctx, nil, []string{s.supplierID, "not-an-id"})
		require.NoError(t, err)
		require.Len(t, got, 1)
		x := got[0]
		assert.Equal(t, a.ID, x.ID)
		assert.Equal(t, "Beispiel GmbH", x.SupplierName)
		assert.Equal(t, int64(1210), x.Owed())
		assert.Equal(t, 1, x.Payments)
		assert.Equal(t, int64(500), x.PaidMinor)
		assert.Equal(t, sha('a'), x.Attachments[0].SHA256)
		assert.Equal(t, []incoming.SourceRef{{Source: incoming.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "77"}}, x.Sources)

		all, err := repo.AllStored(ctx)
		require.NoError(t, err)
		assert.Len(t, all, 2)
		return nil
	}))
}

// The merge moves everything hanging on the removed document onto the
// kept one, and deletes it.
func TestIncomingDedupe_MergeMovesEverything(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		keep := bookedIncoming(t, ctx, repo, s, "F-1", 1000, day, sha('a'))
		drop := bookedIncoming(t, ctx, repo, s, "F-1b", 1000, day, sha('a'), 1210)
		// A draft's custom field moves onto a draft kept; a booked kept
		// one's fields are fixed.
		draft, err := incoming.New(tid, incoming.Receipt, "EUR", day)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, draft))
		otherDraft, err := incoming.New(tid, incoming.Receipt, "EUR", day)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, otherDraft))
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: drop.ID, FileName: "extra.pdf", ContentType: "application/pdf",
			SizeBytes: 3, SHA256: sha('c'), URL: "mem://extra", CreatedAt: day}))
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error, q) }
		exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id) VALUES (?, 'adm', 'purchase', '77', ?), (?, 'adm', 'purchase_booked', '77', ?)`,
			tid, drop.ID, tid, drop.ID)
		var account, txID, def string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency) VALUES (?, 'Bank', 'bank', 'EUR') RETURNING id`, tid).Scan(&account).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO bank_transactions (tenant_id, account_id, booking_date, amount_minor, source) VALUES (?, ?, ?, -1210, 'manual') RETURNING id`,
			tid, account, day).Scan(&txID).Error)
		exec(`INSERT INTO bank_match_proposals (tenant_id, transaction_id, incoming_document_id, reasons) VALUES (?, ?, ?, '{amount}')`, tid, txID, drop.ID)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO custom_field_definitions (tenant_id, entity, key, labels, type) VALUES (?, 'incoming_document', 'project', '{"en": "Project"}', 'text') RETURNING id`,
			tid).Scan(&def).Error)
		exec(`INSERT INTO custom_field_values (tenant_id, definition_id, entity_id, value_text) VALUES (?, ?, ?, 'P-7')`, tid, def, draft.ID)

		merged, err := repo.Merge(ctx, keep.ID, drop.ID)
		require.NoError(t, err)
		require.Len(t, merged.Removed, 1, "the copy of the file keep has")
		assert.Equal(t, "mem://F-1b", merged.Removed[0].URL)
		assert.Equal(t, 1, merged.Files)

		_, err = repo.Get(ctx, drop.ID)
		assert.ErrorIs(t, err, incoming.ErrNotFound)
		got, err := repo.Get(ctx, keep.ID)
		require.NoError(t, err)
		assert.Len(t, got.Payments, 1)
		assert.Len(t, got.Attachments, 2)
		count := func(q string, args ...any) int64 {
			var n int64
			require.NoError(t, tx(ctx).Raw(q, args...).Scan(&n).Error, q)
			return n
		}
		assert.EqualValues(t, 2, count(`SELECT count(*) FROM moneybird_import_links WHERE target_id = ?`, keep.ID))
		assert.EqualValues(t, 1, count(`SELECT count(*) FROM bank_match_proposals WHERE incoming_document_id = ?`, keep.ID))
		_, err = repo.Merge(ctx, otherDraft.ID, draft.ID)
		require.NoError(t, err)
		assert.EqualValues(t, 1, count(`SELECT count(*) FROM custom_field_values WHERE entity_id = ?`, otherDraft.ID))
		return nil
	}))
}

func TestIncomingDedupe_MergeRefusesAssetsAndOneBatch(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		keep := bookedIncoming(t, ctx, repo, s, "F-1", 1000, day, "")
		drop := bookedIncoming(t, ctx, repo, s, "F-2", 1000, day, "")
		var asset, depreciation string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '0100', 'Equipment', 'fixed_assets') RETURNING id`, tid).Scan(&asset).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '0109', 'Depreciation', 'fixed_assets') RETURNING id`, tid).Scan(&depreciation).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO fixed_assets (tenant_id, name, purchase_date, cost_minor, life_months, start_month,
				asset_account_id, depreciation_account_id, expense_account_id, incoming_document_id, incoming_line_position)
			VALUES (?, 'Laptop', ?, 1000, 36, ?, ?, ?, ?, ?, 0)`, tid, day, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), asset, depreciation, s.expense, drop.ID).Error)
		_, err := repo.Merge(ctx, keep.ID, drop.ID)
		return err
	})
	assert.ErrorIs(t, err, incoming.ErrMergeAssets)
}

// A merge never edits the journal: the removed document's entry is
// reversed, the kept one's and the moved payment's posted again, and the
// books balance; the creditors owe what the kept document still owes.
func TestIncomingDedupe_MergeKeepsTheBooksBalanced(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	journalRepo, ledgerRepo, setups := repositories.NewJournalRepo(gdb), repositories.NewLedgerRepo(gdb), repositories.NewLedgerSetupRepo(gdb)
	settingsRepo, docRepo, bankRepo := repositories.NewTenantSettingsRepo(gdb), repositories.NewIncomingDocumentRepo(gdb), repositories.NewBankingRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	poster := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: repositories.NewInvoiceRepo(gdb),
		Documents: docRepo, Bank: bankRepo, Matches: bankRepo, Outbox: outbox,
	})
	svc := appincoming.NewService(gdb, docRepo, repositories.NewVATCodeRepo(gdb), settingsRepo, noFiles{}, outbox).
		WithClock(func() time.Time { return day.AddDate(0, 0, 5) }).
		WithDedupe(appincoming.Dedupe{Store: docRepo, Refs: repositories.NewPartyRepo(gdb), Merger: docRepo, Bookings: docRepo,
			Locks: repositories.NewPeriodsRepo(gdb)})

	roles := map[ledger.Role]string{}
	var keep, drop *incoming.Document
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		for _, a := range plan {
			roles[a.Role] = a.ID
		}
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: day.AddDate(0, -1, 0)}))
		// The plan has the accounts: only a supplier and a VAT code to add.
		var s incomingSeed
		for _, a := range plan {
			if a.Type == ledger.Expenses && s.expense == "" {
				s.expense = a.ID
			}
		}
		sup := &suppliersDomain.Supplier{TenantID: tid, Name: "Beispiel GmbH", Status: suppliersDomain.SupplierStatusActive, CreatedAt: day, UpdatedAt: day}
		require.NoError(t, repositories.NewSupplierRepo(gdb).Create(ctx, sup))
		s.supplierID = sup.ID
		require.NoError(t, tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, '21%', 'purchase', 2100) RETURNING id`, tid).Scan(&s.vatID).Error)
		keep = bookedIncoming(t, ctx, docRepo, s, "F-1", 1000, day, sha('a'))
		drop = bookedIncoming(t, ctx, docRepo, s, "F-1", 1000, day, sha('a'), 1210)
		return nil
	}))
	n, err := poster.SyncAll(ctx, false)
	require.NoError(t, err)
	require.Zero(t, n)

	balances := func() (map[string]int64, int) {
		out := map[string]int64{}
		var entries int
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var rows []struct {
				AccountID string
				Sum       int64
			}
			require.NoError(t, tx(ctx).Raw(`SELECT ledger_account_id AS account_id, sum(amount_minor) AS sum FROM journal_lines GROUP BY ledger_account_id`).Scan(&rows).Error)
			for _, r := range rows {
				out[r.AccountID] = r.Sum
			}
			return tx(ctx).Raw(`SELECT count(*) FROM journal_entries`).Scan(&entries).Error
		}))
		return out, entries
	}
	before, entriesBefore := balances()
	assert.Equal(t, int64(-1210), before[roles[ledger.RoleCreditors]], "both booked, one paid: one still owed")

	got, err := svc.Merge(ctx, keep.ID, drop.ID)
	require.NoError(t, err)
	assert.Equal(t, incoming.StatePaid, got.Settlement(day).State)

	var repost []any
	for _, e := range outbox.Events {
		if e.Subject == "incoming.document.merged" {
			repost, _ = e.Payload["data"].(map[string]any)["repost"].([]any)
		}
	}
	require.Len(t, repost, 3)
	for _, r := range repost {
		typ, id, _ := strings.Cut(r.(string), ":")
		require.NoError(t, poster.Sync(ctx, posting.SourceType(typ), id))
	}

	after, entriesAfter := balances()
	var total int64
	for _, v := range after {
		total += v
	}
	assert.Zero(t, total, "the journal balances")
	assert.Zero(t, after[roles[ledger.RoleCreditors]], "the kept document is paid: nothing owed")
	assert.Equal(t, before[roles[ledger.RoleInputVAT]]-210, after[roles[ledger.RoleInputVAT]], "the VAT of the copy is reversed")
	assert.Greater(t, entriesAfter, entriesBefore, "entries are added, never edited or deleted")
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var reversed int
		require.NoError(t, tx(ctx).Raw(`SELECT count(*) FROM journal_entries e JOIN journal_entries r ON r.reverses_entry_id = e.id
			WHERE e.source_type = 'incoming_document' AND e.source_id = ?`, drop.ID).Scan(&reversed).Error)
		assert.Equal(t, 1, reversed, "the removed document's entry is reversed")
		return nil
	}))
}

func TestIncomingDedupe_AllStoredIsQuickOnManyDocuments(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	n := volume(10000, 1000)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error, q) }
		// n booked invoices, every hundredth sharing its file and number
		// with the one before.
		exec(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			SELECT ?, 'purchase_invoice', 'booked', ?, 'F-' || (g - CASE WHEN g % 100 = 0 THEN 1 ELSE 0 END), DATE '2026-01-01' + (g % 300), 'EUR'
			FROM generate_series(1, ?) g`, tid, s.supplierID, n)
		exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			SELECT tenant_id, id, 0, 'Paper', 1000, 1000 + (row_number() OVER (ORDER BY reference))::int, 2100 FROM incoming_documents`)
		exec(`INSERT INTO incoming_document_attachments (tenant_id, document_id, file_name, content_type, size_bytes, sha256, url)
			SELECT tenant_id, id, reference || '.pdf', 'application/pdf', 10, encode(sha256(reference::bytea), 'hex'), 'mem://' || id FROM incoming_documents`)
		return nil
	}))
	repo := repositories.NewIncomingDocumentRepo(db)
	// All of them is a few queries, whatever the number of documents:
	// never one per document.
	reads := queryPlans(t, ctx, db, func(ctx context.Context) error {
		_, err := repo.AllStored(ctx)
		return err
	})
	assert.LessOrEqual(t, len(reads), 6, "queries for %d documents", n)

	start := time.Now()
	var all []incoming.Stored
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) (err error) {
		all, err = repo.AllStored(ctx)
		return err
	}))
	pairs := incoming.Suspected(all)
	elapsed := time.Since(start)
	assert.Len(t, all, n)
	assert.Len(t, pairs, n/100, "each hundredth with the one before")
	assertNotSlow(t, elapsed, 3*time.Second)
}

// noFiles is file storage that keeps nothing (the merge test stores no
// bytes).
type noFiles struct{ pms.FileStorage }

func (noFiles) Delete(context.Context, string) error { return nil }

func TestIncomingDedupe_SharedCountsTheDocumentsHoldingEachFile(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(db)
	_, ctx := newTestTenant()
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		a := bookedIncoming(t, ctx, repo, s, "F-1", 1000, day, sha('a'))
		bookedIncoming(t, ctx, repo, s, "F-2", 1000, day, sha('a'))
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: a.ID, FileName: "again.pdf", ContentType: "application/pdf",
			SizeBytes: 10, SHA256: sha('a'), URL: "mem://again", CreatedAt: day}))
		bookedIncoming(t, ctx, repo, s, "F-3", 1000, day, sha('c'))

		got, err := repo.Shared(ctx, []string{sha('a'), sha('c'), sha('z')})
		require.NoError(t, err)
		assert.Equal(t, incoming.Shared{sha('a'): 2, sha('c'): 1}, got, "documents, not files")
		return nil
	}))
}

func TestIncomingDedupe_HeldByAssets(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		doc := bookedIncoming(t, ctx, repo, s, "F-1", 1000, day, "")
		var asset, depreciation string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '0100', 'Equipment', 'fixed_assets') RETURNING id`, tid).Scan(&asset).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '0109', 'Depreciation', 'fixed_assets') RETURNING id`, tid).Scan(&depreciation).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO fixed_assets (tenant_id, name, purchase_date, cost_minor, life_months, start_month,
				asset_account_id, depreciation_account_id, expense_account_id, incoming_document_id, incoming_line_position)
			VALUES (?, 'Laptop', ?, 1000, 36, ?, ?, ?, ?, ?, 0)`, tid, day, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), asset, depreciation, s.expense, doc.ID).Error)
		plain := bookedIncoming(t, ctx, repo, s, "F-2", 1000, day, "")
		require.NoError(t, repo.Held(ctx, plain.ID))
		require.NoError(t, repo.Delete(ctx, plain.ID))
		assert.ErrorIs(t, repo.Held(ctx, doc.ID), incoming.ErrUnbookHasAssets)
		return repo.Delete(ctx, doc.ID)
	})
	assert.ErrorIs(t, err, incoming.ErrUnbookHasAssets)
}
