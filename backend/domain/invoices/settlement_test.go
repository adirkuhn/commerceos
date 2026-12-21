package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// issued is a 121.00 invoice (100.00 + 21% VAT) dated day, due in 14 days.
func issued() invoices.Invoice {
	inv := draft(line("Consulting", 1000, 10000, 2100))
	inv.ID = "inv-1"
	if err := inv.Issue("2026-0001", day); err != nil {
		panic(err)
	}
	return inv
}

func paid(amount int64) invoices.Payment {
	return invoices.Payment{ID: "p", InvoiceID: "inv-1", PaidOn: day, AmountMinor: amount}
}

func TestSettlement_Open(t *testing.T) {
	inv := issued()

	s := inv.Settlement(day)

	assert.Equal(t, invoices.Settlement{Gross: 12100, Balance: 12100, State: invoices.StateOpen}, s)
}

func TestSettlement_PartPaid(t *testing.T) {
	inv := issued()
	inv.Payments = []invoices.Payment{paid(5000), paid(2100)}

	s := inv.Settlement(day)

	assert.Equal(t, int64(7100), s.Paid)
	assert.Equal(t, int64(5000), s.Balance)
	assert.Equal(t, invoices.StateOpen, s.State)
}

func TestSettlement_Paid(t *testing.T) {
	inv := issued()
	inv.Payments = []invoices.Payment{paid(12100)}

	assert.Equal(t, invoices.StatePaid, inv.Settlement(day.AddDate(0, 2, 0)).State, "a paid invoice is never overdue")
	assert.False(t, inv.Overdue(day.AddDate(0, 2, 0)))
}

func TestSettlement_Overdue(t *testing.T) {
	inv := issued()
	inv.Payments = []invoices.Payment{paid(100)}

	assert.Equal(t, invoices.StateOpen, inv.Settlement(day.AddDate(0, 0, 14)).State, "due today is not late yet")
	assert.Equal(t, invoices.StateOverdue, inv.Settlement(day.AddDate(0, 0, 15)).State)
	assert.True(t, inv.Overdue(day.AddDate(0, 0, 15)))
}

func TestSettlement_CreditedAndRefunded(t *testing.T) {
	inv := issued()
	inv.Payments = []invoices.Payment{paid(12100)}
	inv.CreditNotes = []invoices.CreditNoteRef{{ID: "cn", Number: "2026-0002", IssueDate: day, GrossMinor: -2420}}

	s := inv.Settlement(day)
	assert.Equal(t, int64(-2420), s.Credited)
	assert.Equal(t, int64(-2420), s.Balance, "the customer paid more than is still owed")
	assert.Equal(t, invoices.StateRefundDue, s.State)

	inv.Payments = append(inv.Payments, paid(-2420))
	assert.Equal(t, invoices.StatePaid, inv.Settlement(day).State, "a refund settles it")
}

func TestSettlement_FullyCreditedBeforePayment(t *testing.T) {
	inv := issued()
	inv.CreditNotes = []invoices.CreditNoteRef{{GrossMinor: -12100}}

	assert.Equal(t, invoices.StatePaid, inv.Settlement(day.AddDate(1, 0, 0)).State)
}

func TestSettlement_NoneForDraftsAndCreditNotes(t *testing.T) {
	assert.Equal(t, invoices.StateNone, draft(line("a", 1000, 100, 0)).Settlement(day).State)

	note, err := issued().CreditNote()
	require.NoError(t, err)
	require.NoError(t, note.Issue("2026-0002", day))
	assert.Equal(t, invoices.StateNone, note.Settlement(day.AddDate(1, 0, 0)).State)
	assert.False(t, note.Overdue(day.AddDate(1, 0, 0)))
}

func TestNewPayment(t *testing.T) {
	inv := issued()

	p, err := inv.NewPayment(day.Add(15*time.Hour), 5000, "  bank transfer ", day.Add(20*time.Hour))

	require.NoError(t, err)
	assert.Equal(t, invoices.Payment{InvoiceID: "inv-1", PaidOn: day, AmountMinor: 5000, Note: "bank transfer"}, p)
}

func TestNewPayment_Refused(t *testing.T) {
	note, err := issued().CreditNote()
	require.NoError(t, err)
	require.NoError(t, note.Issue("2026-0002", day))

	cases := []struct {
		name   string
		inv    invoices.Invoice
		paidOn time.Time
		amount int64
		want   error
	}{
		{"draft", draft(line("a", 1000, 100, 0)), day, 100, invoices.ErrNotIssued},
		{"credit note", note, day, -100, invoices.ErrPaymentOnCreditNote},
		{"zero", issued(), day, 0, invoices.ErrPaymentZero},
		{"future", issued(), day.AddDate(0, 0, 1), 100, invoices.ErrPaymentInFuture},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.inv.NewPayment(tc.paidOn, tc.amount, "", day)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestCreditNote_CopiesTheInvoiceNegated(t *testing.T) {
	inv := issued()
	inv.CustomerID, inv.Reference, inv.Language, inv.PricesIncludeTax = ptr("cust-1"), "PO-7", "nl", true
	inv.BillTo.City, inv.WorkflowID = "Utrecht", ptr("wf-export")
	inv.Lines[0].ID, inv.Lines[0].ProductID = "line-1", ptr("prod-1")

	note, err := inv.CreditNote()

	require.NoError(t, err)
	assert.True(t, note.IsCreditNote())
	assert.Equal(t, "inv-1", *note.CreditsInvoiceID)
	assert.Equal(t, "2026-0001", note.CreditsNumber)
	assert.Equal(t, "wf-export", *note.WorkflowID, "numbered in the invoice's series")
	assert.Equal(t, invoices.Draft, note.Status)
	assert.Empty(t, note.ID)
	assert.Empty(t, note.Number)
	assert.Nil(t, note.IssueDate)
	assert.Nil(t, note.DueDate)
	assert.Zero(t, note.PaymentTermDays, "nothing to pay on a credit note")
	assert.Equal(t, inv.BillTo, note.BillTo)
	assert.Equal(t, "cust-1", *note.CustomerID)
	assert.Equal(t, "PO-7", note.Reference)
	assert.Equal(t, "nl", note.Language)
	assert.True(t, note.PricesIncludeTax)
	require.Len(t, note.Lines, 1)
	assert.Equal(t, int64(-1000), note.Lines[0].QuantityMilli)
	assert.Equal(t, int64(10000), note.Lines[0].UnitPriceMinor)
	assert.Empty(t, note.Lines[0].ID)
	assert.Equal(t, "prod-1", *note.Lines[0].ProductID)
	assert.Equal(t, -inv.Totals().Gross, note.Totals().Gross)

	note.Lines[0].Description = "changed"
	assert.Equal(t, "Consulting", inv.Lines[0].Description, "the copy shares nothing with the invoice")
}

func TestCreditNote_Refused(t *testing.T) {
	note, err := issued().CreditNote()
	require.NoError(t, err)
	require.NoError(t, note.Issue("2026-0002", day))
	full := issued()
	full.CreditNotes = []invoices.CreditNoteRef{{GrossMinor: -12100}}

	_, err = draft(line("a", 1000, 100, 0)).CreditNote()
	assert.ErrorIs(t, err, invoices.ErrNotIssued)
	_, err = note.CreditNote()
	assert.ErrorIs(t, err, invoices.ErrCreditOfCreditNote)
	_, err = full.CreditNote()
	assert.ErrorIs(t, err, invoices.ErrNothingToCredit)
}

func TestCreditNote_OfAnExternalInvoice(t *testing.T) {
	inv := external()
	inv.ID = "ext-1"

	note, err := inv.CreditNote()

	require.NoError(t, err)
	assert.Equal(t, "ext-1", *note.CreditsInvoiceID)
	assert.Equal(t, "OLD-17", note.CreditsNumber)
	assert.False(t, note.External, "the credit note is the shop's own")
	assert.Nil(t, note.File)
	assert.Equal(t, invoices.Draft, note.Status)
	require.Len(t, note.Lines, 1)
	assert.Equal(t, int64(-1000), note.Lines[0].QuantityMilli)
	assert.Equal(t, -inv.Totals().Gross, note.Totals().Gross)
	assert.True(t, inv.External, "the invoice stays external")
}

func TestCreditNote_OfAnExternalInvoiceRefused(t *testing.T) {
	notIssued := draft(line("a", 1000, 100, 0))
	notIssued.External = true
	full := external()
	full.CreditNotes = []invoices.CreditNoteRef{{GrossMinor: -full.Totals().Gross}}

	_, err := notIssued.CreditNote()
	assert.ErrorIs(t, err, invoices.ErrNotIssued)
	_, err = full.CreditNote()
	assert.ErrorIs(t, err, invoices.ErrNothingToCredit)
}

func TestCheckCredit_OfAnExternalInvoice(t *testing.T) {
	inv := external()
	note, err := inv.CreditNote()
	require.NoError(t, err)

	note.Lines = []invoices.Line{line("Part", -1000, 5000, 2100)}
	assert.NoError(t, invoices.CheckCredit(inv, note), "part of it")

	note.Lines = []invoices.Line{line("Too much", -1000, 10001, 2100)}
	assert.ErrorIs(t, invoices.CheckCredit(inv, note), invoices.ErrCreditExceedsInvoice)
}

func TestCheckCredit(t *testing.T) {
	inv := issued()
	inv.CreditNotes = []invoices.CreditNoteRef{{GrossMinor: -2100}}
	note, err := inv.CreditNote()
	require.NoError(t, err)

	note.Lines = []invoices.Line{line("Discount", -1000, 8264, 2100)} // -99.99 incl. VAT
	assert.NoError(t, invoices.CheckCredit(inv, note), "99.99 of the 100.00 left")

	note.Lines = []invoices.Line{line("Discount", -1000, 8265, 2100)}
	assert.ErrorIs(t, invoices.CheckCredit(inv, note), invoices.ErrCreditExceedsInvoice)

	note.Lines = []invoices.Line{line("Oops", 1000, 100, 2100)}
	assert.ErrorIs(t, invoices.CheckCredit(inv, note), invoices.ErrCreditNotNegative)
}

func TestWaitingPayment_isOneNotMatchedWithTheBankNorBookedElsewhere(t *testing.T) {
	inv := issued()
	tx, acc := "tx-1", "acc-1"
	inv.Payments = []invoices.Payment{
		{ID: "p-bank", PaidOn: day, AmountMinor: 5000, BankTransactionID: &tx, BankLink: "manual"},
		{ID: "p-acc", PaidOn: day, AmountMinor: 5000, LedgerAccountID: &acc},
		{ID: "p-open", PaidOn: day, AmountMinor: 5000},
	}
	p, ok := inv.WaitingPayment(day, 5000)
	require.True(t, ok)
	assert.Equal(t, "p-open", p.ID)
	_, ok = inv.WaitingPayment(day, 4000)
	assert.False(t, ok, "another amount")
	_, ok = inv.WaitingPayment(day.AddDate(0, 0, 1), 5000)
	assert.False(t, ok, "another day")
	assert.True(t, inv.Payments[2].Waiting())
	assert.False(t, inv.Payments[0].Waiting())
	assert.False(t, inv.Payments[1].Waiting())
}
