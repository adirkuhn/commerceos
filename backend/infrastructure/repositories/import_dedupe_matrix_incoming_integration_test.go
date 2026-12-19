//go:build integration

package repositories_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The cross-source matrix, incoming documents and their payments: every
// source that stores them, each pair in both orders and each source
// twice, with the same real-world record; and records that only look
// alike, which stay apart.

// incomingMatrixEnv is a shop whose bookkeeping import's stand-in books
// hold one purchase invoice (supplier Beispiel GmbH, reference INV-9,
// 100.00 + 21% VAT, file invoiceFile), with the shop's own ways in: an
// upload, a mail, a purchase order's receiving, bank matching.
type incomingMatrixEnv struct {
	t        *testing.T
	shop     importTestShop
	docs     *appincoming.Service
	receive  *appprocurement.UploadInvoiceUseCase
	bank     *bankingapp.Service
	post     *postingapp.Service
	po       string
	account  string
	files    [][]byte
	mails    int
	uploaded []string
	kind     incoming.Kind
}

const incomingMatrixDay = "2026-02-03"

// purchaseRecord is the books' purchase invoice id with a file and the
// payments given (amounts in decimals, paid on payDay).
func purchaseRecord(id, attachment int, reference string, payments ...string) string {
	pays := ""
	for i, p := range payments {
		if i > 0 {
			pays += ", "
		}
		pays += fmt.Sprintf(`{"id": %d, "payment_date": "2026-02-04", "price": %q}`, id*10+i, p)
	}
	return fmt.Sprintf(`{"id": %d, "contact_id": 31, "reference": %q, "date": %q, "due_date": "2026-03-03", "state": "open", "currency": "EUR",
		"total_price_incl_tax": "121.0",
		"details": [{"ledger_account_id": 2, "tax_rate_id": 22, "amount_decimal": "1", "description": "Ads", "price": "100"}],
		"attachments": [{"id": %d, "filename": "inv-%d.pdf", "content_type": "application/pdf"}],
		"payments": [%s]}`, id, reference, incomingMatrixDay, attachment, id, pays)
}

// newIncomingMatrixEnv makes the shop; records are the books' purchase
// invoices (purchaseRecord), files their files in order.
// kind is the books' kind of them: purchase invoices or receipts.
func newIncomingMatrixEnv(t *testing.T, kind incoming.Kind, records []string, files [][]byte) *incomingMatrixEnv {
	path := "documents/purchase_invoices"
	if kind == incoming.Receipt {
		path = "documents/receipts"
	}
	o := standInBooksOptions{Synced: map[string][]string{"sales_invoices": {}, "financial_mutations": {}, "contacts": {},
		"documents/purchase_invoices": {}, path: records}, Files: map[string]string{}}
	for i := range records {
		o.Files[fmt.Sprintf("/100/%s/%d/attachments/%d/download", path, 40+i, 90+i)] = string(files[i])
	}
	srv := standInBooks(t, o)
	t.Cleanup(srv.Close)
	now := time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC)
	shop := newImportShop(t, srv, now)
	db := shop.db
	repo := repositories.NewIncomingDocumentRepo(db)
	fileStore := storage.NewLocalStorage(t.TempDir(), "http://files.example.com")
	docs := appincoming.NewService(db, repo, repositories.NewVATCodeRepo(db), repositories.NewTenantSettingsRepo(db), fileStore, shop.outbox).
		WithEmails(repo).WithDedupe(incominghandler.Dedupe(db, repo)).
		WithPaymentRefs(repositories.NewPaymentDedupeRepo(db))
	receive := appprocurement.NewUploadInvoiceUseCase(db, repositories.NewPurchaseOrderRepo(db), repositories.NewReceivingRecordRepo(db),
		repositories.NewReceivingParsingJobRepo(db), fileStore, shop.outbox).
		WithIncoming(repo).WithDeliveries(repositories.NewIncomingDeliveryRepo(db)).
		WithDedupe(appincoming.Finder{Store: repo}, repo)
	bankRepo := repositories.NewBankingRepo(db)
	bank := bankingapp.NewService(db, bankRepo, shop.outbox).WithClock(func() time.Time { return now }).
		WithShop(repositories.NewTenantSettingsRepo(db)).
		WithMatching(bankRepo, repositories.NewInvoiceRepo(db), invoicehandler.NewService(db, shop.outbox), repo, docs).WithSources(bankRepo)
	journal := repositories.NewJournalRepo(db)
	ledgerRepo := repositories.NewLedgerRepo(db)
	post := postingapp.NewService(postingapp.Deps{
		DB: db, Poster: journalapp.NewPoster(journal, ledgerRepo, repositories.NewPeriodsRepo(db), shop.outbox), Entries: journal,
		Index: repositories.NewPostingRepo(db), Chart: ledgerRepo, Setups: repositories.NewLedgerSetupRepo(db),
		Settings: repositories.NewTenantSettingsRepo(db), Invoices: repositories.NewInvoiceRepo(db),
		Documents: repo, Bank: bankRepo, Matches: bankRepo, Outbox: shop.outbox,
	})

	// The supplier the books name (same name and email), with an order
	// the invoice is for.
	supplier := shop.value(`INSERT INTO suppliers (tenant_id, name, email, status) VALUES (current_setting('app.current_tenant')::uuid,
		'Beispiel GmbH', 'info@example.com', 'active') RETURNING id`)
	var po string
	require.NoError(t, tenant.WithTenant(shop.ctx, db, func(ctx context.Context) error {
		p := procurementDomain.PurchaseOrder{TenantID: shop.tid, SupplierID: &supplier, Status: procurementDomain.PurchaseOrderStatusSent,
			CurrencyCode: "EUR", CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewPurchaseOrderRepo(db).Create(ctx, &p); err != nil {
			return err
		}
		po = p.ID
		return nil
	}))
	a, err := bank.CreateAccount(tenant.WithRole(shop.ctx, tenant.RoleCustomerAdmin), banking.AccountInput{Name: "Business", Kind: banking.KindBank,
		IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
	require.NoError(t, err)
	return &incomingMatrixEnv{t: t, shop: shop, docs: docs, receive: receive, bank: bank, post: post, po: po, account: a.ID, files: files, kind: kind}
}

var incomingSources = []string{"bookkeeping import", "upload", "email", "purchase order receiving"}

// deliver lets one source bring the documents (their files) in.
func (e *incomingMatrixEnv) deliver(source string) {
	t := e.t
	switch source {
	case "bookkeeping import":
		_, err := e.shop.svc.Start(e.shop.ctx, "good-token", "100")
		require.NoError(t, err)
		require.NoError(t, e.shop.svc.RunDue(context.Background()))
		st, err := e.shop.svc.Status(e.shop.ctx)
		require.NoError(t, err)
		require.Equal(t, mbimport.Done, st.Job.State, st.Job.LastError)
		for _, p := range st.Problems {
			if !p.Note {
				t.Logf("import problem: %+v", p)
			}
		}
	case "upload":
		for i, f := range e.files {
			d, _, err := e.docs.Upload(e.shop.ctx, e.kind, "EUR", []appincoming.Upload{{Name: fmt.Sprintf("bill-%d.pdf", i), Data: f}})
			require.NoError(t, err)
			e.uploaded = append(e.uploaded, d.ID)
		}
	case "email":
		e.mails++
		var ups []appincoming.Upload
		for i, f := range e.files {
			ups = append(ups, appincoming.Upload{Name: fmt.Sprintf("bill-%d.pdf", i), Data: f})
		}
		_, err := e.docs.AddFromEmail(e.shop.ctx, appincoming.EmailInput{Key: emailin.Key(fmt.Sprintf("<mail-%d@example.com>", e.mails), nil),
			From: "billing@example.com", Subject: "Your invoice", ReceivedAt: time.Date(2026, 2, 4, 8, 0, 0, 0, time.UTC)}, ups)
		require.NoError(t, err)
	case "purchase order receiving":
		for i, f := range e.files {
			_, err := e.receive.Execute(e.shop.ctx, appprocurement.UploadInvoiceInput{PurchaseOrderID: e.po,
				FileName: fmt.Sprintf("bill-%d.pdf", i), ContentType: "application/pdf", Data: bytes.NewReader(f)})
			require.NoError(t, err)
		}
	default:
		t.Fatalf("no source %q", source)
	}
}

// keyed says the document carries the source's link or id.
func (e *incomingMatrixEnv) keyed(source, docID string) bool {
	switch source {
	case "bookkeeping import":
		return e.shop.count(`SELECT count(*) FROM moneybird_import_links WHERE kind = 'purchase' AND target_id = ?`, docID) > 0
	case "upload":
		for _, id := range e.uploaded {
			if id == docID {
				return true
			}
		}
		return false
	case "email":
		return e.shop.count(`SELECT count(*) FROM incoming_documents WHERE id = ? AND email_id IS NOT NULL`, docID)+
			e.shop.count(`SELECT count(*) FROM external_refs WHERE entity = 'incoming_document' AND entity_id = ? AND source = 'email'`, docID) > 0
	case "purchase order receiving":
		return e.shop.count(`SELECT count(*) FROM incoming_documents d JOIN receiving_records r ON r.id = d.receiving_record_id
			WHERE d.id = ? AND r.purchase_order_id = ?`, docID, e.po) > 0
	}
	return false
}

func (e *incomingMatrixEnv) documents() []string {
	var ids []string
	require.NoError(e.t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT id::text FROM incoming_documents ORDER BY created_at, id`).Scan(&ids).Error
	}))
	return ids
}

// roleBalance is what the ledger account of a role holds once the
// journal caught up.
func (e *incomingMatrixEnv) roleBalance(role string) int64 {
	_, err := e.post.SyncAll(e.shop.ctx, false)
	require.NoError(e.t, err)
	return ledgerBalance(e.t, e.shop.ctx, e.shop.db, e.shop.value(`SELECT id::text FROM ledger_accounts WHERE role = ?`, role))
}

// costBooked is what the expense category of the books' line holds.
func (e *incomingMatrixEnv) costBooked() int64 {
	_, err := e.post.SyncAll(e.shop.ctx, false)
	require.NoError(e.t, err)
	return ledgerBalance(e.t, e.shop.ctx, e.shop.db, e.shop.value(`SELECT id::text FROM ledger_accounts WHERE code = '4710'`))
}

// incomingPairSkip names the ordered pairs a document is knowingly
// stored twice for, and why.
func incomingPairSkip(a, b string) string {
	if a == "bookkeeping import" && b == "purchase order receiving" {
		return "by design (#79): a receiving never takes over a booked document (it would change its booking); a new draft is started and the two are listed as a pair to merge"
	}
	return ""
}

func TestDedupeMatrix_IncomingDocuments(t *testing.T) {
	t.Parallel()
	file := []byte("%PDF-1.4 purchase invoice INV-9")
	for _, a := range incomingSources {
		for _, b := range incomingSources {
			t.Run(a+" then "+b, func(t *testing.T) {
				t.Parallel()
				if why := incomingPairSkip(a, b); why != "" {
					t.Skip(why)
				}
				e := newIncomingMatrixEnv(t, incoming.PurchaseInvoice, []string{purchaseRecord(40, 90, "INV-9")}, [][]byte{file})
				e.deliver(a)
				e.deliver(b)
				docs := e.documents()
				require.Len(t, docs, 1, "one document for the one bill")
				assert.True(t, e.keyed(a, docs[0]), "%s's link is on the document", a)
				assert.True(t, e.keyed(b, docs[0]), "%s's link is on the document", b)
				if a == "bookkeeping import" || b == "bookkeeping import" {
					assert.Equal(t, int64(10000), e.costBooked(), "the journal counts it once")
				}
			})
		}
	}
	// Two receipts of one shop, same amount, same day, two files: both
	// stay, whichever source brings them first.
	for _, a := range incomingSources {
		for _, b := range incomingSources {
			t.Run("two look-alike bills: "+a+" then "+b, func(t *testing.T) {
				t.Parallel()
				if why := incomingPairSkip(a, b); why != "" {
					t.Skip(why)
				}
				// Receipts; bills (with their numbers) where an order's
				// receiving is a source, as that takes bills only.
				kind, refs := incoming.Receipt, []string{"", ""}
				if a == "purchase order receiving" || b == "purchase order receiving" {
					kind, refs = incoming.PurchaseInvoice, []string{"R-1", "R-2"}
				}
				e := newIncomingMatrixEnv(t, kind, []string{purchaseRecord(40, 90, refs[0]), purchaseRecord(41, 91, refs[1])},
					[][]byte{[]byte("%PDF-1.4 till receipt one"), []byte("%PDF-1.4 till receipt two")})
				e.deliver(a)
				e.deliver(b)
				docs := e.documents()
				require.Len(t, docs, 2, "two genuine bills stay two")
				for _, s := range []string{a, b} {
					for _, d := range docs {
						assert.True(t, e.keyed(s, d), "%s's link is on each", s)
					}
				}
				if a == "bookkeeping import" || b == "bookkeeping import" {
					assert.Equal(t, int64(20000), e.costBooked())
				}
			})
		}
	}
}

// The supplier payments: the bookkeeping import's (with its source id)
// and bank matching's (a payment booked with its bank transaction).
var incomingPaymentSources = []string{"bookkeeping import", "bank matching"}

// matchBank matches each amount with a bank transaction of its own on the
// document the import brought (or uploaded); a transaction matched
// before is not matched again.
func (e *incomingMatrixEnv) matchBank(docID string, amounts ...int64) {
	t := e.t
	admin := tenant.WithRole(e.shop.ctx, tenant.RoleCustomerAdmin)
	for i, amt := range amounts {
		desc := fmt.Sprintf("payment %d", i+1)
		id := e.shop.value(`SELECT COALESCE((SELECT id::text FROM bank_transactions WHERE description = ? LIMIT 1), '')`, desc)
		if id == "" {
			tr, err := e.bank.CreateTransaction(admin, e.account, banking.TransactionInput{BookingDate: time.Date(2026, 2, 4, 0, 0, 0, 0, time.UTC),
				AmountMinor: -amt, CounterpartyName: "Beispiel GmbH", Description: desc})
			require.NoError(t, err)
			id = tr.ID
		}
		if e.shop.count(`SELECT count(*) FROM incoming_document_payments WHERE bank_transaction_id = ?`, id) > 0 {
			continue
		}
		_, err := e.bank.Link(admin, id, bankingapp.LinkInput{IncomingID: docID, AmountMinor: amt})
		require.NoError(t, err)
	}
}

// bookUploaded uploads the bill and books it by hand as the books did:
// 100.00 on an expense category, 21% VAT.
func (e *incomingMatrixEnv) bookUploaded() string {
	t := e.t
	e.deliver("upload")
	id := e.uploaded[len(e.uploaded)-1]
	supplier := e.shop.value(`SELECT id::text FROM suppliers WHERE name = 'Beispiel GmbH'`)
	vatID := e.shop.value(`SELECT id::text FROM vat_codes WHERE key = 'purchase_high'`)
	expense := e.shop.value(`SELECT id::text FROM ledger_accounts WHERE type = 'expenses' AND role = '' ORDER BY code LIMIT 1`)
	day := time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC)
	_, err := e.docs.Update(e.shop.ctx, id, appincoming.UpdateInput{SupplierID: &supplier, Reference: "INV-9", DocumentDate: &day, Currency: "EUR",
		Lines: []appincoming.LineInput{{Description: "Ads", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: &vatID, LedgerAccountID: &expense}}})
	require.NoError(t, err)
	_, err = e.docs.Book(e.shop.ctx, id)
	require.NoError(t, err)
	return id
}

func (e *incomingMatrixEnv) payments() []string {
	var ids []string
	require.NoError(e.t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT id::text FROM incoming_document_payments ORDER BY id`).Scan(&ids).Error
	}))
	return ids
}

func (e *incomingMatrixEnv) paymentKeyed(source, paymentID string) bool {
	switch source {
	case "bookkeeping import":
		return e.shop.count(`SELECT count(*) FROM external_refs WHERE entity = 'incoming_payment' AND entity_id = ? AND source = 'bookkeeping_import'`,
			paymentID) > 0
	case "bank matching":
		return e.shop.count(`SELECT count(*) FROM incoming_document_payments WHERE id = ? AND bank_transaction_id IS NOT NULL`, paymentID) > 0
	}
	return false
}

func TestDedupeMatrix_IncomingPayments(t *testing.T) {
	t.Parallel()
	file := []byte("%PDF-1.4 purchase invoice INV-9")
	run := func(t *testing.T, a, b string, amounts []int64, books ...string) {
		e := newIncomingMatrixEnv(t, incoming.PurchaseInvoice, []string{purchaseRecord(40, 90, "INV-9", books...)}, [][]byte{file})
		// A payment source other than the import pays the document here:
		// the one the import brought, else the bill as uploaded and
		// booked by hand (which the import then takes in by its file).
		var doc string
		for _, s := range []string{a, b} {
			if s == "bookkeeping import" {
				e.deliver(s)
				continue
			}
			if doc == "" {
				if docs := e.documents(); len(docs) > 0 {
					doc = docs[0]
				} else {
					doc = e.bookUploaded()
				}
			}
			e.matchBank(doc, amounts...)
		}
		pays := e.payments()
		require.Len(t, pays, len(amounts), "one payment per real payment")
		for _, s := range []string{a, b} {
			if s == "bookkeeping import" && a == "bank matching" {
				// By design: the import links its bill to the document
				// paid here already and leaves its payments out (never
				// paid twice), so no payment carries its id.
				assert.Equal(t, 1, e.shop.count(`SELECT count(*) FROM moneybird_import_links WHERE kind = 'purchase' AND target_id = ?`, doc))
				continue
			}
			for _, p := range pays {
				assert.True(t, e.paymentKeyed(s, p), "%s's id is on payment %s", s, p)
			}
		}
		if a == "bookkeeping import" || b == "bookkeeping import" {
			assert.Zero(t, e.roleBalance("creditors"), "the bill is paid once: nothing owed, nothing overpaid")
		}
	}
	for _, a := range incomingPaymentSources {
		for _, b := range incomingPaymentSources {
			t.Run(a+" then "+b, func(t *testing.T) {
				t.Parallel()
				run(t, a, b, []int64{12100}, "121")
			})
		}
	}
	// Two part payments of the same amount on the same day, each with a
	// bank transaction of its own: both stay.
	for _, a := range incomingPaymentSources {
		for _, b := range incomingPaymentSources {
			t.Run("two equal part payments: "+a+" then "+b, func(t *testing.T) {
				t.Parallel()
				run(t, a, b, []int64{6050, 6050}, "60.5", "60.5")
			})
		}
	}
}
