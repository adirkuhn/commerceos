package incoming_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

var today = time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)

var pdf = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")

func str(s string) *string { return &s }

type deps struct {
	repo   *memDocs
	files  *memFiles
	outbox *eventrecordtest.Outbox
}

func newDeps() deps {
	return deps{repo: newMemDocs(), files: newMemFiles(), outbox: &eventrecordtest.Outbox{}}
}

func (d deps) svc(t *testing.T) *appincoming.Service {
	return appincoming.NewService(mockDB(t, 4), d.repo, codes(), stubShop{s: settingsDomain.TenantSettings{DefaultCurrency: "EUR"}}, d.files, d.outbox).
		WithClock(func() time.Time { return today })
}

func filled() appincoming.UpdateInput {
	date, due := today.AddDate(0, 0, -3), today.AddDate(0, 0, 11)
	return appincoming.UpdateInput{
		SupplierID: str("sup-1"), Reference: "F-2026-17", DocumentDate: &date, DueDate: &due, Currency: "eur",
		Lines: []appincoming.LineInput{{Description: "Paper", QuantityMilli: 2000, UnitPriceMinor: 1000, VATCodeID: str("p21"), LedgerAccountID: str("acc-office")}},
	}
}

func TestCreate_UploadMakesADraftWithItsFile(t *testing.T) {
	d := newDeps()

	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: `C:\scans\factuur 17.pdf`, Data: pdf}})

	require.NoError(t, err)
	assert.Equal(t, incoming.Draft, doc.Status)
	assert.Equal(t, "EUR", doc.Currency, "the shop's currency")
	require.Len(t, doc.Attachments, 1)
	a := doc.Attachments[0]
	assert.Equal(t, "factuur 17.pdf", a.FileName)
	assert.Equal(t, "application/pdf", a.ContentType)
	assert.Len(t, a.SHA256, 64)
	assert.Equal(t, pdf, d.files.files[a.URL])

	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "incoming.document.created", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), "factuur", "no file names in events")
}

func TestCreate_RefusesAFileThatIsNotADocument(t *testing.T) {
	d := newDeps()

	_, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", []appincoming.Upload{
		{Name: "a.pdf", Data: pdf}, {Name: "x.pdf", Data: []byte("<html><body>hi</body></html>")},
	})

	assert.ErrorIs(t, err, incoming.ErrFileType)
	assert.Empty(t, d.files.files, "the first file is not kept either")
	assert.Empty(t, d.repo.byID)
}

func TestCreate_XMLInvoiceIsAccepted(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "USD", []appincoming.Upload{{Name: "inv.xml", Data: []byte(`<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"></Invoice>`)}})
	require.NoError(t, err)
	assert.Equal(t, "USD", doc.Currency)
	assert.Equal(t, "application/xml", doc.Attachments[0].ContentType)
}

func TestCreate_FailingSaveRemovesStoredFiles(t *testing.T) {
	d := newDeps()
	d.repo.err = fmt.Errorf("db down")

	_, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})

	assert.Error(t, err)
	assert.Empty(t, d.files.files)
	assert.Len(t, d.files.deleted, 1)
}

func TestUpdate_FillsInWithPurchaseCodesOnly(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
	require.NoError(t, err)

	got, err := d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)
	assert.Equal(t, "EUR", got.Currency)
	assert.Equal(t, 2100, got.Lines[0].VATRateBasisPoints)
	assert.Equal(t, int64(2420), got.Totals().Gross)

	for _, code := range []string{"s21", "old", "nope"} {
		in := filled()
		in.Lines[0].VATCodeID = str(code)
		_, err = d.svc(t).Update(shopCtx(), doc.ID, in)
		assert.ErrorIs(t, err, incoming.ErrUnknownVATCode, code)
	}
}

func TestUpdate_ChangesKind(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
	require.NoError(t, err)

	in := filled()
	in.Kind, in.Lines = incoming.General, nil
	got, err := d.svc(t).Update(shopCtx(), doc.ID, in)

	require.NoError(t, err)
	assert.Equal(t, incoming.General, got.Kind)
}

func bookedDoc(t *testing.T, d deps) *incoming.Document {
	t.Helper()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	_, err = d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)
	got, err := d.svc(t).Book(shopCtx(), doc.ID)
	require.NoError(t, err)
	return got
}

func TestBook_ThenPayByHand(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	assert.Equal(t, incoming.Booked, doc.Status)
	assert.Equal(t, incoming.StateOpen, doc.Settlement(today).State)

	got, err := d.svc(t).RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: today, AmountMinor: 1000})
	require.NoError(t, err)
	assert.Equal(t, incoming.StatePartlyPaid, got.Settlement(today).State)

	got, err = d.svc(t).RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: today, AmountMinor: 1420})
	require.NoError(t, err)
	assert.Equal(t, incoming.StatePaid, got.Settlement(today).State)

	_, err = d.svc(t).Unbook(shopCtx(), doc.ID)
	assert.ErrorIs(t, err, incoming.ErrHasPayments)

	got, err = d.svc(t).DeletePayment(shopCtx(), doc.ID, got.Payments[0].ID)
	require.NoError(t, err)
	assert.Len(t, got.Payments, 1)
	_, err = d.svc(t).DeletePayment(shopCtx(), doc.ID, "nope")
	assert.ErrorIs(t, err, incoming.ErrPaymentNotFound)

	assert.Equal(t, []string{
		"incoming.document.created", "incoming.document.updated", "incoming.document.booked",
		"incoming.payment.recorded", "incoming.payment.recorded", "incoming.payment.deleted",
	}, d.outbox.Subjects())
}

func TestDelete_OnlyDraftsAndTheirFiles(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	assert.ErrorIs(t, d.svc(t).Delete(shopCtx(), doc.ID), incoming.ErrNotDraft)

	_, err := d.svc(t).Unbook(shopCtx(), doc.ID)
	require.NoError(t, err)
	require.NoError(t, d.svc(t).Delete(shopCtx(), doc.ID))
	assert.Empty(t, d.repo.byID)
	assert.Empty(t, d.files.files)
}

func TestAttachments_AddReadAndRemove(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", nil)
	require.NoError(t, err)

	got, err := d.svc(t).AddAttachment(shopCtx(), doc.ID, appincoming.Upload{Name: "bon.pdf", Data: pdf})
	require.NoError(t, err)
	att := got.Attachments[0]

	f, err := d.svc(t).Attachment(shopCtx(), doc.ID, att.ID)
	require.NoError(t, err)
	assert.Equal(t, "bon.pdf", f.Name)
	assert.Equal(t, "application/pdf", f.ContentType)
	assert.Equal(t, pdf, f.Data)

	got, err = d.svc(t).DeleteAttachment(shopCtx(), doc.ID, att.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Attachments)
	assert.Empty(t, d.files.files)

	_, err = d.svc(t).Attachment(shopCtx(), doc.ID, att.ID)
	assert.ErrorIs(t, err, incoming.ErrAttachmentNotFound)
}

func TestDeleteAttachment_KeepsThePurchaseOrdersFile(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
	require.NoError(t, err)
	stored := d.repo.byID[doc.ID]
	stored.Attachments = []incoming.Attachment{{ID: "rec-1", URL: "mem://po.pdf", FromReceiving: true}}
	d.repo.byID[doc.ID] = stored

	_, err = d.svc(t).DeleteAttachment(shopCtx(), doc.ID, "rec-1")
	assert.ErrorIs(t, err, incoming.ErrAttachmentFromOrder)
	require.NoError(t, d.svc(t).Delete(shopCtx(), doc.ID))
	assert.Empty(t, d.files.deleted, "the order's file stays")
}

func TestDuplicates_SameFileUploadedTwice(t *testing.T) {
	d := newDeps()
	first, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	second, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "b.pdf", Data: pdf}})
	require.NoError(t, err)
	third, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", nil)
	require.NoError(t, err)

	dups, err := d.svc(t).Duplicates(shopCtx(), second.ID)
	require.NoError(t, err)
	require.Len(t, dups, 1)
	assert.Equal(t, first.ID, dups[0].Document.ID)
	assert.Equal(t, []incoming.Reason{incoming.SameFile}, dups[0].Reasons)

	list, err := d.svc(t).List(shopCtx(), incoming.Filter{}, incoming.StateNone)
	require.NoError(t, err)
	marked := map[string]bool{}
	for _, l := range list {
		marked[l.ID] = l.PossibleDuplicate
	}
	assert.Equal(t, map[string]bool{first.ID: true, second.ID: true, third.ID: false}, marked)
}

func TestList_ByPaymentState(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	_, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", nil)
	require.NoError(t, err)

	open, err := d.svc(t).List(shopCtx(), incoming.Filter{}, incoming.StateOpen)
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, doc.ID, open[0].ID)
}

func TestRecordPayment_TodayIsTheShopsDay(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	// 23:30 UTC on 10 March is already 11 March in Amsterdam.
	late := time.Date(2026, 3, 10, 23, 30, 0, 0, time.UTC)
	svc := appincoming.NewService(mockDB(t, 4), d.repo, codes(),
		stubShop{s: settingsDomain.TenantSettings{DefaultCurrency: "EUR", Timezone: "Europe/Amsterdam"}}, d.files, d.outbox).
		WithClock(func() time.Time { return late })

	_, err := svc.RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), AmountMinor: 100})
	assert.ErrorIs(t, err, incoming.ErrPaymentInFuture)

	_, err = svc.RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC), AmountMinor: 100})
	require.NoError(t, err, "the shop's today is accepted")
}

func TestRecordPayment_paidElsewhereKeepsItsAccount(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	got, err := d.svc(t).RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: today, AmountMinor: 2420, LedgerAccountID: str("acc-lease")})
	require.NoError(t, err)
	assert.Equal(t, str("acc-lease"), got.Payments[0].LedgerAccountID)
}

func TestBookPaymentOn_aWaitingPaymentGoesOnTheAccount(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	got, err := d.svc(t).RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: today, AmountMinor: 2420})
	require.NoError(t, err)
	pay := got.Payments[0].ID

	require.NoError(t, d.svc(t).BookPaymentOn(shopCtx(), doc.ID, pay, "acc-lease"))
	assert.Equal(t, str("acc-lease"), d.repo.byID[doc.ID].Payments[0].LedgerAccountID)
	e := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, events.IncomingPaymentBooked.Subject, e.Subject)
	assert.Equal(t, map[string]any{"document_id": doc.ID, "ledger_account_id": "acc-lease"}, e.Data())

	assert.ErrorIs(t, d.svc(t).BookPaymentOn(shopCtx(), doc.ID, pay, "acc-other"), incoming.ErrPaymentBooked)
	assert.ErrorIs(t, d.svc(t).BookPaymentOn(shopCtx(), doc.ID, "nope", "acc-lease"), incoming.ErrPaymentNotFound)
}

func TestFillCategories_givesBookedLinesWithoutOneTheirCategory(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	in := filled()
	in.Lines = append(in.Lines, appincoming.LineInput{Description: "Van", QuantityMilli: 1000, UnitPriceMinor: 900000, VATCodeID: str("p21")})
	_, err = d.svc(t).Update(shopCtx(), doc.ID, in)
	require.NoError(t, err)
	_, err = d.svc(t).Book(shopCtx(), doc.ID)
	require.NoError(t, err)

	n, err := d.svc(t).FillCategories(shopCtx(), doc.ID, map[int]string{0: "acc-other", 1: "acc-van"})
	require.NoError(t, err)
	assert.Equal(t, 1, n, "only the line without a category")
	lines := d.repo.byID[doc.ID].Lines
	assert.Equal(t, str("acc-office"), lines[0].LedgerAccountID, "a category given stays")
	assert.Equal(t, str("acc-van"), lines[1].LedgerAccountID)
	assert.Equal(t, incoming.Booked, d.repo.byID[doc.ID].Status)
	e := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, events.IncomingDocumentRecategorised.Subject, e.Subject)

	before := len(d.outbox.Events)
	n, err = d.svc(t).FillCategories(shopCtx(), doc.ID, map[int]string{1: "acc-other"})
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Len(t, d.outbox.Events, before, "nothing changed, nothing told")
}

// Banking records the payment a bank match makes through the use case,
// in its own transaction (#210, as #173 for sales invoices): one
// incoming.payment.recorded with the payload a payment by hand has.
func TestAddPaymentInTx_recordsABankPaymentWithItsEvent(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	p, err := doc.NewPayment(today, 2420, "", today)
	require.NoError(t, err)
	txID := "tx-1"
	p.BankTransactionID, p.BankLink, p.CreatedAt = &txID, "manual", today
	before := len(d.outbox.Events)

	require.NoError(t, d.svc(t).AddPaymentInTx(shopCtx(), &p))

	require.NotEmpty(t, p.ID)
	stored := d.repo.byID[doc.ID]
	require.Len(t, stored.Payments, 1)
	assert.Equal(t, "tx-1", *stored.Payments[0].BankTransactionID)
	require.Len(t, d.outbox.Events, before+1, "one event")
	e := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, events.IncomingPaymentRecorded.Subject, e.Subject)
	assert.Equal(t, p.ID, e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"document_id": doc.ID, "amount_minor_units": float64(2420), "currency": doc.Currency,
		"paid_on": today.Format(time.DateOnly), "balance_minor_units": float64(0)}, e.Data())
}

// Unlinking a bank match deletes the payment through the use case, in
// banking's transaction: one incoming.payment.deleted naming the bank
// transaction, so the books post it again.
func TestDeletePaymentInTx_deletesABankPaymentWithItsEvent(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	p, err := doc.NewPayment(today, 2420, "", today)
	require.NoError(t, err)
	txID := "tx-1"
	p.BankTransactionID, p.BankLink, p.CreatedAt = &txID, "manual", today
	require.NoError(t, d.svc(t).AddPaymentInTx(shopCtx(), &p))
	before := len(d.outbox.Events)

	require.NoError(t, d.svc(t).DeletePaymentInTx(shopCtx(), doc.ID, p.ID))

	assert.Empty(t, d.repo.byID[doc.ID].Payments)
	require.Len(t, d.outbox.Events, before+1, "one event")
	e := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, events.IncomingPaymentDeleted.Subject, e.Subject)
	assert.Equal(t, p.ID, e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"document_id": doc.ID, "amount_minor_units": float64(2420), "bank_transaction_id": "tx-1"}, e.Data())

	assert.ErrorIs(t, d.svc(t).DeletePaymentInTx(shopCtx(), doc.ID, "gone"), incoming.ErrPaymentNotFound)
}

// Banking books a payment that waited for its bank transaction through
// the use case, in its own transaction (#224): one incoming.payment.booked
// naming the transaction, the payload it had when banking recorded it.
func TestBookPaymentInTx_booksAWaitingPaymentOnItsBankTransaction(t *testing.T) {
	d := newDeps()
	doc := bookedDoc(t, d)
	got, err := d.svc(t).RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: today, AmountMinor: 2420})
	require.NoError(t, err)
	p := got.Payments[0]
	txID := "tx-1"
	p.BankTransactionID, p.BankLink = &txID, "auto"
	before := len(d.outbox.Events)

	require.NoError(t, d.svc(t).BookPaymentInTx(shopCtx(), p))

	stored := d.repo.byID[doc.ID].Payments[0]
	assert.Equal(t, str("tx-1"), stored.BankTransactionID)
	assert.Equal(t, "auto", stored.BankLink)
	require.Len(t, d.outbox.Events, before+1, "one event")
	e := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, events.IncomingPaymentBooked.Subject, e.Subject)
	assert.Equal(t, p.ID, e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"document_id": doc.ID, "bank_transaction_id": "tx-1"}, e.Data())

	p.ID = "nope"
	assert.ErrorIs(t, d.svc(t).BookPaymentInTx(shopCtx(), p), incoming.ErrPaymentNotFound)
}
