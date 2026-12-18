package incoming_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestKind_CreditNoteIsAPayableKind(t *testing.T) {
	assert.True(t, incoming.CreditNote.Valid())
	assert.True(t, incoming.CreditNote.Payable())
	assert.False(t, incoming.Kind("credit").Valid())
}

func TestKind_Sign(t *testing.T) {
	assert.Equal(t, int64(1), incoming.PurchaseInvoice.Sign())
	assert.Equal(t, int64(1), incoming.Receipt.Sign())
	assert.Equal(t, int64(-1), incoming.CreditNote.Sign())
}

func TestKind_CreditNoteLearnsAsAPurchaseInvoice(t *testing.T) {
	assert.Equal(t, incoming.PurchaseInvoice, incoming.CreditNote.MemoryKind())
	assert.Equal(t, incoming.Receipt, incoming.Receipt.MemoryKind())
	assert.Equal(t, incoming.PurchaseInvoice, incoming.PurchaseInvoice.MemoryKind())
}

func creditNote(t *testing.T, lines ...incoming.Line) *incoming.Document {
	t.Helper()
	d := draft(t, incoming.CreditNote, lines...)
	require.NoError(t, d.Book(day))
	return d
}

// A credit note is typed in as printed, positive; the supplier owes the
// shop what it comes to.
func TestCreditNote_TotalsAsPrintedOwedReversed(t *testing.T) {
	d := creditNote(t, line("Return", 2000, 5000, 2100))
	assert.Equal(t, int64(12100), d.Totals().Gross)
	assert.Equal(t, int64(-12100), d.Owed())
	s := d.Settlement(day)
	assert.Equal(t, int64(-12100), s.Gross)
	assert.Equal(t, int64(-12100), s.Balance)
	assert.Equal(t, incoming.StateOpen, s.State)
}

// Money received from the supplier is a negative payment.
func TestCreditNote_SettledByMoneyReceived(t *testing.T) {
	d := creditNote(t, line("Return", 1000, 10000, 0))
	d.Payments = []incoming.Payment{{AmountMinor: -4000}}
	assert.Equal(t, incoming.StatePartlyPaid, d.Settlement(day).State)
	assert.Equal(t, int64(-6000), d.Settlement(day).Balance)
	d.Payments = append(d.Payments, incoming.Payment{AmountMinor: -6000})
	assert.Equal(t, incoming.StatePaid, d.Settlement(day).State)
	d.Payments = append(d.Payments, incoming.Payment{AmountMinor: -1})
	assert.Equal(t, incoming.StateOverpaid, d.Settlement(day).State)
}

func TestCreditNote_NeedsSupplierAndReference(t *testing.T) {
	d, err := incoming.New("t", incoming.CreditNote, "EUR", day)
	require.NoError(t, err)
	require.NoError(t, d.Revise(incoming.Input{DocumentDate: &day, Currency: "EUR", Lines: []incoming.Line{line("x", 1000, 100, 0)}}, day))
	assert.ErrorIs(t, d.Book(day), incoming.ErrSupplierMissing)
	require.NoError(t, d.Revise(incoming.Input{SupplierID: str("s"), DocumentDate: &day, Currency: "EUR", Lines: []incoming.Line{line("x", 1000, 100, 0)}}, day))
	assert.ErrorIs(t, d.Book(day), incoming.ErrReferenceMissing)
}

func TestCreditNote_KeepsTheInvoiceItCorrects(t *testing.T) {
	d := draft(t, incoming.CreditNote)
	require.NoError(t, d.Revise(incoming.Input{Currency: "EUR", CorrectsReference: " FAC FRA1/4685 "}, day))
	assert.Equal(t, "FAC FRA1/4685", d.CorrectsReference)

	err := d.Revise(incoming.Input{Currency: "EUR", CorrectsReference: strings.Repeat("x", 101)}, day)
	assert.ErrorIs(t, err, incoming.ErrReferenceTooLong)
}

// Only a credit note corrects an invoice; another kind drops the field.
func TestCorrectsReference_OnlyOnACreditNote(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice)
	require.NoError(t, d.Revise(incoming.Input{Currency: "EUR", CorrectsReference: "FAC 1"}, day))
	assert.Empty(t, d.CorrectsReference)

	c := draft(t, incoming.CreditNote)
	require.NoError(t, c.Revise(incoming.Input{Currency: "EUR", CorrectsReference: "FAC 1"}, day))
	require.NoError(t, c.SetKind(incoming.PurchaseInvoice))
	assert.Empty(t, c.CorrectsReference)
}

// A credit note is no duplicate of the invoice of the same amount it
// corrects.
func TestDuplicates_CreditNoteIsNotItsInvoice(t *testing.T) {
	inv := booked(t, line("Rice", 1000, 10000, 0))
	cn := creditNote(t, line("Rice", 1000, 10000, 0))
	cn.ID, cn.Reference = "doc-2", "NC-1"
	assert.Empty(t, incoming.Duplicates(*cn, []incoming.Document{*inv}, nil))
}

func TestLessons_CreditNoteTeachesAsAPurchaseInvoice(t *testing.T) {
	l := line("Return", 1000, 100, 0)
	l.LedgerAccountID = str("acc-1")
	d := creditNote(t, l)
	for _, e := range d.Lessons() {
		assert.Equal(t, incoming.PurchaseInvoice, e.Kind)
	}
	assert.NotEmpty(t, d.Lessons())
}

// Reading a credit note again keeps the invoice it corrects.
func TestApply_KeepsTheInvoiceACreditNoteCorrects(t *testing.T) {
	d := draft(t, incoming.CreditNote)
	require.NoError(t, d.Revise(incoming.Input{SupplierID: d.SupplierID, Reference: d.Reference, Currency: "EUR", CorrectsReference: "FAC 1"}, day))
	var r incoming.Recognition
	_, err := r.Apply(d, incoming.Proposal{Reference: incoming.Propose("NC-2", incoming.MarkRead)}, day)
	require.NoError(t, err)
	assert.Equal(t, "FAC 1", d.CorrectsReference)
}
