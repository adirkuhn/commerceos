package banking_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

// supplierCredit is a booked credit note of 60.50 from a supplier, typed
// in as printed.
func (d batchDeps) supplierCredit(id, reference, supplierID string) *incoming.Document {
	doc := d.supplierBill(id, reference, supplierID)
	doc.Kind = incoming.CreditNote
	return doc
}

// Money in from the supplier settles its credit note: it is suggested for
// the incoming amount and recorded as money received (a negative payment).
func TestCreditNote_MoneyInFromTheSupplierSettlesIt(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.supplierCredit("doc-1", "NC-2026-17", "sup-1")
	tx := manualTx(t, svc, acc, 6050, "credit NC-2026-17")

	sug, err := svc.Suggest(shopCtx(), tx.ID)
	require.NoError(t, err)
	require.NotEmpty(t, sug.Documents)
	assert.Equal(t, "doc-1", sug.Documents[0].ID)

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1"})
	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	require.Len(t, d.inc.byID["doc-1"].Payments, 1)
	assert.Equal(t, int64(-6050), d.inc.byID["doc-1"].Payments[0].AmountMinor)
	assert.Equal(t, incoming.StatePaid, d.inc.byID["doc-1"].Settlement(now).State)
}

func TestCreditNote_MoneyOutDoesNotPayIt(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.supplierCredit("doc-1", "NC-1", "sup-1")
	tx := manualTx(t, svc, acc, -6050, "out")

	_, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1"})
	assert.ErrorIs(t, err, banking.ErrLinkSign)
}

// A credit note is money to receive: never paid out in a payment batch,
// not even once the supplier paid back too much.
func TestCreditNote_NotInAPaymentBatch(t *testing.T) {
	svc, d, acc := setupBatches(t)
	d.supplierCredit("doc-1", "NC-1", "sup-1")
	over := d.supplierCredit("doc-2", "NC-2", "sup-1")
	over.Payments = []incoming.Payment{{ID: "p0", AmountMinor: -7050, PaidOn: now}}

	got, err := svc.Payables(shopCtx(), nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	problems, err := svc.CheckBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(),
		Items: []banking.BatchItemInput{{DocumentID: "doc-2", AmountMinor: 1000}}})
	require.NoError(t, err)
	require.Len(t, problems, 1)
	assert.ErrorIs(t, problems[0].Err, banking.ErrBatchNotPayable)
}
