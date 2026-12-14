package banking_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/sepa"
	"github.com/adirkuhn/commerceos/domain/settings"
)

// memBatches keeps payment batches in memory; what is paid of an item is
// read from the incoming documents' payments, as the database does.
type memBatches struct {
	inc       *memIncoming
	byID      map[string]*banking.PaymentBatch
	suppliers map[string]banking.SupplierBank
	seq       int
}

func (m *memBatches) paid(itemID string) int64 {
	var sum int64
	for _, d := range m.inc.byID {
		for _, p := range d.Payments {
			if p.BatchItemID != nil && *p.BatchItemID == itemID {
				sum += p.AmountMinor
			}
		}
	}
	return sum
}

func (m *memBatches) read(b banking.PaymentBatch) banking.PaymentBatch {
	b.Items = append([]banking.BatchItem(nil), b.Items...)
	for i := range b.Items {
		b.Items[i].PaidMinor = m.paid(b.Items[i].ID)
	}
	return b
}

func (m *memBatches) CreateBatch(_ context.Context, b *banking.PaymentBatch) error {
	m.seq++
	b.ID = fmt.Sprintf("0b3c2a9e-0000-4000-8000-%012d", m.seq)
	for i := range b.Items {
		b.Items[i].ID, b.Items[i].BatchID = fmt.Sprintf("1b3c2a9e-%04d-4000-8000-%012d", m.seq, i), b.ID
	}
	c := *b
	m.byID[b.ID] = &c
	return nil
}

func (m *memBatches) GetBatch(_ context.Context, id string) (*banking.PaymentBatch, error) {
	b, ok := m.byID[id]
	if !ok {
		return nil, banking.ErrBatchNotFound
	}
	out := m.read(*b)
	return &out, nil
}

func (m *memBatches) ListBatches(context.Context) ([]banking.PaymentBatch, error) {
	var out []banking.PaymentBatch
	for _, b := range m.byID {
		out = append(out, m.read(*b))
	}
	return out, nil
}

func (m *memBatches) MarkExported(_ context.Context, id string, at time.Time) error {
	if b := m.byID[id]; b.ExportedAt == nil {
		b.ExportedAt = &at
	}
	return nil
}

func (m *memBatches) MarkSentToRevolut(_ context.Context, id, draftID string, at time.Time) error {
	b := m.byID[id]
	if b.ExportedAt != nil {
		return banking.ErrBatchRevolutSent
	}
	b.SentToRevolut(draftID, at)
	return nil
}

func (m *memBatches) DeleteBatch(_ context.Context, id string) error {
	delete(m.byID, id)
	return nil
}

func (m *memBatches) OpenItems(_ context.Context, ids []string) ([]banking.OpenBatchItem, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []banking.OpenBatchItem
	for _, b := range m.byID {
		for _, it := range m.read(*b).Items {
			if it.Open() > 0 && (ids == nil || want[it.DocumentID]) {
				out = append(out, banking.OpenBatchItem{ItemID: it.ID, BatchID: b.ID, DocumentID: it.DocumentID, Open: it.Open(),
					ExecutionDate: b.ExecutionDate, Exported: b.ExportedAt != nil, CreditorIBAN: it.CreditorIBAN, Method: b.Method})
			}
		}
	}
	return out, nil
}

func (m *memBatches) SupplierBankDetails(_ context.Context, ids []string) (map[string]banking.SupplierBank, error) {
	out := map[string]banking.SupplierBank{}
	for _, id := range ids {
		if s, ok := m.suppliers[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

type fixedCompany struct{ p settings.CompanyProfile }

func (f fixedCompany) Get(context.Context) (*settings.CompanyProfile, error) {
	c := f.p
	return &c, nil
}

type batchDeps struct {
	matchDeps
	batches *memBatches
}

func setupBatches(t *testing.T) (*bankingapp.Service, batchDeps, string) {
	svc, d := setupMatch(t)
	b := &memBatches{inc: d.inc, byID: map[string]*banking.PaymentBatch{}, suppliers: map[string]banking.SupplierBank{
		"sup-1": {Name: "Beispiel GmbH", IBAN: "NL20INGB0001234567", BIC: "INGBNL2A"},
		"sup-2": {Name: "Example Cloud Ltd"},
	}}
	svc = svc.WithBatches(b, fixedCompany{settings.CompanyProfile{LegalName: "Example Shop B.V."}})
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	return svc, batchDeps{matchDeps: d, batches: b}, a.ID
}

// supplierBill is a booked purchase invoice of 60.50 from a supplier.
func (d batchDeps) supplierBill(id, reference, supplierID string) *incoming.Document {
	doc := d.bookedBill(id, reference)
	doc.SupplierID = &supplierID
	return doc
}

func tomorrow() time.Time { return now.AddDate(0, 0, 1) }

func TestPayables_ListsWhatCanBePaid(t *testing.T) {
	svc, d, _ := setupBatches(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")
	d.supplierBill("doc-2", "INV-2", "sup-2")
	draft := d.supplierBill("doc-3", "INV-3", "sup-1")
	draft.Status = incoming.Draft

	got, err := svc.Payables(shopCtx(), nil)

	require.NoError(t, err)
	require.Len(t, got, 2)
	byID := map[string]banking.Payee{}
	for _, p := range got {
		byID[p.DocumentID] = p
	}
	assert.Equal(t, int64(6050), byID["doc-1"].OpenMinor)
	assert.Equal(t, "NL20INGB0001234567", byID["doc-1"].IBAN)
	assert.Equal(t, "Beispiel GmbH", byID["doc-1"].SupplierName)
	assert.ErrorIs(t, byID["doc-2"].Problem(6050), banking.ErrBatchSupplierIBAN)
}

func TestCreateBatch_ThenRefusesTheSameDocumentAgain(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")

	b, problems, err := svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(),
		Items: []banking.BatchItemInput{{DocumentID: "doc-1"}}})
	require.NoError(t, err)
	assert.Empty(t, problems)
	assert.Equal(t, banking.BatchDraft, b.Status())
	assert.Equal(t, int64(6050), b.Total())

	e := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, "bank.payment_batch.created", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), "NL20INGB", "no IBANs in events")
	assert.NotContains(t, fmt.Sprint(e.Payload), "Beispiel")

	_, problems, err = svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(),
		Items: []banking.BatchItemInput{{DocumentID: "doc-1"}}})
	assert.ErrorIs(t, err, banking.ErrBatchItemsInvalid)
	require.Len(t, problems, 1)
	assert.ErrorIs(t, problems[0].Err, banking.ErrBatchInOtherBatch)

	payees, err := svc.Payables(shopCtx(), nil)
	require.NoError(t, err)
	assert.True(t, payees[0].InOpenBatch, "flagged so it is not paid twice")
}

func TestCheckBatch_ProblemsWithoutSaving(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.supplierBill("doc-1", "INV-1", "sup-2")

	problems, err := svc.CheckBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(),
		Items: []banking.BatchItemInput{{DocumentID: "doc-1"}}})

	require.NoError(t, err)
	require.Len(t, problems, 1)
	assert.ErrorIs(t, problems[0].Err, banking.ErrBatchSupplierIBAN)
	assert.Empty(t, d.batches.byID)
}

func TestExportBatch_WritesTheFileAndMarksIt(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")
	b, _, err := svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(), Items: []banking.BatchItemInput{{DocumentID: "doc-1", AmountMinor: 5000}}})
	require.NoError(t, err)

	file, err := svc.ExportBatch(shopCtx(), b.ID)

	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(file.Name, ".xml"))
	parsed, err := sepa.Parse(file.Data)
	require.NoError(t, err)
	assert.Equal(t, "Example Shop B.V.", parsed.Batches[0].DebtorName)
	assert.Equal(t, int64(5000), parsed.Batches[0].Total())
	got, err := svc.GetBatch(shopCtx(), b.ID)
	require.NoError(t, err)
	assert.Equal(t, banking.BatchExported, got.Status())
}

func TestExportBatch_NeedsTheCompanyName(t *testing.T) {
	svc, d, acc := setupBatches(t)
	svc.WithBatches(d.batches, fixedCompany{})
	d.supplierBill("doc-1", "INV-1", "sup-1")
	b, _, err := svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(), Items: []banking.BatchItemInput{{DocumentID: "doc-1"}}})
	require.NoError(t, err)

	_, err = svc.ExportBatch(shopCtx(), b.ID)
	assert.ErrorIs(t, err, banking.ErrBatchNoCompanyName)
}

func exportedBatch(t *testing.T, svc *bankingapp.Service, d batchDeps, acc string) *banking.PaymentBatch {
	t.Helper()
	d.supplierBill("doc-1", "INV-1", "sup-1")
	d.supplierBill("doc-2", "INV-2", "sup-1")
	b, _, err := svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(),
		Items: []banking.BatchItemInput{{DocumentID: "doc-1"}, {DocumentID: "doc-2", AmountMinor: 3000}}})
	require.NoError(t, err)
	_, err = svc.ExportBatch(shopCtx(), b.ID)
	require.NoError(t, err)
	return b
}

func TestMatchBatch_OneDebitPaysEveryItem(t *testing.T) {
	svc, d, acc := setupBatches(t)
	b := exportedBatch(t, svc, d, acc)
	tx := manualTx(t, svc, acc, -9050, "batch")

	s, err := svc.Suggest(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.Len(t, s.Batches, 1)
	assert.Equal(t, b.ID, s.Batches[0].ID)

	m, err := svc.MatchBatch(shopCtx(), tx.ID, b.ID)

	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	assert.Len(t, m.Payments, 2)
	got, err := svc.GetBatch(shopCtx(), b.ID)
	require.NoError(t, err)
	assert.Equal(t, banking.BatchDone, got.Status())
	assert.Equal(t, incoming.StatePaid, d.inc.byID["doc-1"].Settlement(now).State)
	assert.Equal(t, incoming.StatePartlyPaid, d.inc.byID["doc-2"].Settlement(now).State)
	assert.ErrorIs(t, svc.DeleteBatch(shopCtx(), b.ID), banking.ErrBatchPaid)
}

func TestMatchBatch_Refused(t *testing.T) {
	svc, d, acc := setupBatches(t)
	b := exportedBatch(t, svc, d, acc)
	other := manualTx(t, svc, acc, -100, "x")
	_, err := svc.MatchBatch(shopCtx(), other.ID, b.ID)
	assert.ErrorIs(t, err, banking.ErrBatchAmountDiffers)

	d.supplierBill("doc-9", "INV-9", "sup-1")
	draft, _, err := svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(), Items: []banking.BatchItemInput{{DocumentID: "doc-9"}}})
	require.NoError(t, err)
	tx := manualTx(t, svc, acc, -6050, "y")
	_, err = svc.MatchBatch(shopCtx(), tx.ID, draft.ID)
	assert.ErrorIs(t, err, banking.ErrBatchNotExported)
}

func TestLink_ItemByItemSuggestsAndTicksTheBatch(t *testing.T) {
	svc, d, acc := setupBatches(t)
	b := exportedBatch(t, svc, d, acc)
	tx := manualTx(t, svc, acc, -3000, "transfer")

	s, err := svc.Suggest(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.NotEmpty(t, s.Documents)
	assert.Equal(t, "doc-2", s.Documents[0].ID)
	assert.Contains(t, s.Documents[0].Reasons, banking.ReasonBatch)

	_, err = svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-2"})
	require.NoError(t, err)
	got, err := svc.GetBatch(shopCtx(), b.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(3000), got.Items[1].PaidMinor, "the payment counts for its batch item")

	_, err = svc.Unlink(shopCtx(), tx.ID, bankingapp.UnlinkInput{PaymentID: d.inc.byID["doc-2"].Payments[0].ID})
	require.NoError(t, err)
	got, err = svc.GetBatch(shopCtx(), b.ID)
	require.NoError(t, err)
	assert.Zero(t, got.Items[1].PaidMinor)
}

func TestDeleteBatch_FreesTheDocuments(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")
	b, _, err := svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(), Items: []banking.BatchItemInput{{DocumentID: "doc-1"}}})
	require.NoError(t, err)

	require.NoError(t, svc.DeleteBatch(shopCtx(), b.ID))

	payees, err := svc.Payables(shopCtx(), nil)
	require.NoError(t, err)
	assert.False(t, payees[0].InOpenBatch)
}

func TestRefund_MoneyOutToACustomerOwedMoney(t *testing.T) {
	svc, d, acc := setupBatches(t)
	inv := d.issuedInvoice("inv-1", "2026-0001")
	inv.Payments = []invoices.Payment{{ID: "p0", AmountMinor: 14600, PaidOn: now}} // 25.00 too much
	tx := manualTx(t, svc, acc, -2500, "refund 2026-0001")

	s, err := svc.Suggest(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.NotEmpty(t, s.Documents)
	assert.True(t, s.Documents[0].Refund)

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1"})
	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	assert.Equal(t, int64(-2500), m.Payments[0].AmountMinor)
	assert.Equal(t, invoices.StatePaid, d.inv.byID["inv-1"].Settlement(now).State)
}

func TestRefund_MoneyInFromASupplier(t *testing.T) {
	svc, d, acc := setupBatches(t)
	doc := d.supplierBill("doc-1", "INV-1", "sup-1")
	doc.Payments = []incoming.Payment{{ID: "p0", AmountMinor: 7050, PaidOn: now}} // 10.00 too much
	tx := manualTx(t, svc, acc, 1000, "credit INV-1")

	_, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1", AmountMinor: 1001})
	assert.ErrorIs(t, err, banking.ErrLinkTooMuch)

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1"})
	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	assert.Equal(t, incoming.StatePaid, d.inc.byID["doc-1"].Settlement(now).State)
}

func TestRefund_NotForAnInvoiceThatIsOwed(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.issuedInvoice("inv-1", "2026-0001")
	tx := manualTx(t, svc, acc, -2500, "out")

	_, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1"})
	assert.ErrorIs(t, err, banking.ErrLinkSign, "the customer owes this one; money out cannot pay it")
}
