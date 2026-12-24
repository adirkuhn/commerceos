package oms_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func strp(s string) *string { return &s }

// The issue's Product B, refunded after the invoice: its credit line is
// the whole line, 5.00 + 0.45.
func TestCreditedPart_aWholeLine(t *testing.T) {
	li := exampleOrderLines()[1]
	part := li.CreditedPart(1, 545)
	assert.Equal(t, int64(1), part.Quantity)
	assert.Equal(t, int64(500), part.TotalExclTax())
	assert.Equal(t, int64(45), part.TotalTaxMinorUnits)
	assert.Zero(t, part.RefundedQuantity)
	assert.Zero(t, part.RefundedAmountMinorUnits)
}

// 1 of 3 units for an amount that does not divide evenly: the part is the
// refund's amount to the cent, its VAT the line's share of it, stored as
// the line stores its own.
func TestCreditedPart_partOfALineToTheCent(t *testing.T) {
	for _, includesTax := range []bool{false, true} {
		li := omsDomain.SalesOrderLineItem{Quantity: 3, TotalMinorUnits: 1000, TotalTaxMinorUnits: 90}
		if includesTax {
			li.TotalMinorUnits, li.TotalIncludesTax = 1090, true
		}
		part := li.CreditedPart(1, 363)
		assert.Equal(t, int64(1), part.Quantity)
		assert.Equal(t, int64(363), part.TotalInclTax(), "includes tax %v", includesTax)
		assert.Equal(t, int64(30), part.TotalTaxMinorUnits)
		assert.Equal(t, includesTax, part.TotalIncludesTax)
	}
}

// Never more than the line charged, nor more units than it had.
func TestCreditedPart_cappedAtTheLine(t *testing.T) {
	li := omsDomain.SalesOrderLineItem{Quantity: 2, TotalMinorUnits: 1000, TotalTaxMinorUnits: 90}
	part := li.CreditedPart(5, 99999)
	assert.Equal(t, int64(2), part.Quantity)
	assert.Equal(t, int64(1090), part.TotalInclTax())
}

func TestWithoutRefunds_takesBackOnlyThoseRefunds(t *testing.T) {
	items := exampleOrderLines()
	items[0].RefundedQuantity, items[0].RefundedAmountMinorUnits = 1, 1090
	after := omsDomain.SalesOrderRefunds{{LineItemID: strp("b"), Quantity: 1, AmountMinorUnits: 545}, {Quantity: 1, AmountMinorUnits: 100}}

	got := omsDomain.WithoutRefunds(items, after)

	require.Len(t, got, 3)
	assert.Equal(t, int64(1), got[0].RefundedQuantity, "refunded before: stays")
	assert.Zero(t, got[1].RefundedQuantity)
	assert.Zero(t, got[1].RefundedAmountMinorUnits)
	assert.Equal(t, int64(1), items[1].RefundedQuantity, "the lines given are left as they are")
	assert.Equal(t, items, omsDomain.WithoutRefunds(items, nil))
}

func TestWithoutRefunds_neverBelowZero(t *testing.T) {
	items := []omsDomain.SalesOrderLineItem{{ID: "a", Quantity: 1, RefundedQuantity: 1, RefundedAmountMinorUnits: 100}}
	got := omsDomain.WithoutRefunds(items, omsDomain.SalesOrderRefunds{{LineItemID: strp("a"), Quantity: 3, AmountMinorUnits: 500}})
	assert.Zero(t, got[0].RefundedQuantity)
	assert.Zero(t, got[0].RefundedAmountMinorUnits)
}

func TestRefund_creditNoteDueAndCreditsItself(t *testing.T) {
	change := strp("change-1")
	fresh := omsDomain.SalesOrderRefund{SourceChangeID: change, AmountMinorUnits: 545, LineItemID: strp("b")}
	assert.True(t, fresh.CreditsItself())
	assert.False(t, fresh.CreditNoteDue())

	backfilled := fresh
	backfilled.SourceChangeID = nil
	assert.False(t, backfilled.CreditsItself(), "read in from before: by hand only")

	credited := fresh
	credited.InvoiceID, credited.CreditNoteID, credited.AfterInvoiceIssued = strp("inv"), strp("cn"), true
	assert.False(t, credited.CreditsItself())
	assert.False(t, credited.CreditNoteDue())

	deleted := credited
	deleted.CreditNoteID = nil
	assert.True(t, deleted.CreditNoteDue())
	assert.False(t, deleted.CreditsItself(), "its credit note was deleted on purpose")
}

func TestRefund_checkCreditable(t *testing.T) {
	ok := omsDomain.SalesOrderRefund{AmountMinorUnits: 545, LineItemID: strp("b")}
	assert.NoError(t, ok.CheckCreditable())

	due := ok
	due.InvoiceID, due.AfterInvoiceIssued = strp("inv"), true
	assert.NoError(t, due.CheckCreditable())

	cases := map[error]omsDomain.SalesOrderRefund{}
	credited := due
	credited.CreditNoteID = strp("cn")
	cases[omsDomain.ErrRefundCredited] = credited
	inInvoice := ok
	inInvoice.InvoiceID = strp("inv")
	cases[omsDomain.ErrRefundInInvoice] = inInvoice
	free := ok
	free.AmountMinorUnits = 0
	cases[omsDomain.ErrRefundNothingToCredit] = free
	gone := ok
	gone.LineItemID = nil
	cases[omsDomain.ErrRefundLineGone] = gone
	for want, r := range cases {
		assert.ErrorIs(t, r.CheckCreditable(), want)
	}
}

func TestRefunds_afterInvoiceIssued(t *testing.T) {
	rs := omsDomain.SalesOrderRefunds{{ID: "before"}, {ID: "after", AfterInvoiceIssued: true}}
	got := rs.AfterInvoiceIssued()
	require.Len(t, got, 1)
	assert.Equal(t, "after", got[0].ID)
}
