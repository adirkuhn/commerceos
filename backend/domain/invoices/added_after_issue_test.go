package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func copiedLine(qty, net, vat int64, rate int) invoices.Line {
	return invoices.Line{QuantityMilli: qty * 1000, VATRateBasisPoints: rate, NetMinor: &net, VATMinor: &vat}
}

// #337: a draft credit note takes the items added after its invoice was
// issued while it stays a credit (below zero) -- -10.41 + 7.99 = -2.42.
func TestTakesAddedLines(t *testing.T) {
	original := "inv-1"
	refund := copiedLine(-1, -955, -86, 900) // -10.41 at 9%
	note := invoices.Invoice{Status: invoices.Draft, CreditsInvoiceID: &original, Lines: []invoices.Line{refund}}
	cheaper := []invoices.Line{copiedLine(1, 660, 139, 2100)} // 7.99 at 21%
	same := []invoices.Line{copiedLine(1, 955, 86, 900)}

	assert.True(t, note.TakesAddedLines(cheaper))
	assert.False(t, note.TakesAddedLines(same), "a credit note cannot come to zero or more")

	edited := note
	edited.LinesEdited = true
	assert.False(t, edited.TakesAddedLines(cheaper), "a credit note typed by hand is the shop's")

	issued := note
	issued.Status = invoices.Issued
	assert.False(t, issued.TakesAddedLines(cheaper), "an issued credit note never changes")

	invoice := note
	invoice.CreditsInvoiceID = nil
	assert.False(t, invoice.TakesAddedLines(cheaper), "only a credit note")

	assert.Len(t, note.Lines, 1, "the note itself is not changed")
}
