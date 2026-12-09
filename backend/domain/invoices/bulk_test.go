package invoices_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func TestBulkIDs_TrimsAndDropsRepeats(t *testing.T) {
	got, err := invoices.BulkIDs([]string{" inv-2 ", "inv-1", "inv-2", ""})

	require.NoError(t, err)
	assert.Equal(t, []string{"inv-2", "inv-1"}, got, "in the order given")
}

func TestBulkIDs_Refused(t *testing.T) {
	_, err := invoices.BulkIDs([]string{" ", ""})
	assert.ErrorIs(t, err, invoices.ErrBulkEmpty)

	many := make([]string, invoices.MaxBulk+1)
	for i := range many {
		many[i] = "inv-" + strings.Repeat("x", i+1)
	}
	_, err = invoices.BulkIDs(many)
	assert.ErrorIs(t, err, invoices.ErrBulkTooMany)

	_, err = invoices.BulkIDs(many[:invoices.MaxBulk])
	assert.NoError(t, err)
}

func TestPayInFull(t *testing.T) {
	inv := issued()
	amount, err := inv.PayInFull(day)
	require.NoError(t, err)
	assert.Equal(t, inv.Settlement(day).Balance, amount)
	assert.Positive(t, amount)

	inv.Payments = []invoices.Payment{{AmountMinor: 100}}
	rest, err := inv.PayInFull(day)
	require.NoError(t, err)
	assert.Equal(t, amount-100, rest, "what is left")
}

func TestPayInFull_Refused(t *testing.T) {
	paid := issued()
	paid.Payments = []invoices.Payment{{AmountMinor: paid.Settlement(day).Balance}}
	credits := "inv-0"
	note := issued()
	note.CreditsInvoiceID = &credits

	for name, tc := range map[string]struct {
		inv  invoices.Invoice
		want error
	}{
		"draft":       {draft(line("a", 1000, 100, 0)), invoices.ErrNotIssued},
		"paid":        {paid, invoices.ErrNothingToPay},
		"credit note": {note, invoices.ErrNothingToPay},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := tc.inv.PayInFull(day)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestBulkOutcome_Code(t *testing.T) {
	assert.Empty(t, invoices.BulkOutcome{InvoiceID: "a"}.Code())
	assert.Equal(t, "INVOICE_NOT_DRAFT", invoices.BulkOutcome{InvoiceID: "a", Err: invoices.ErrNotDraft}.Code())
	assert.Equal(t, "INTERNAL", invoices.BulkOutcome{InvoiceID: "a", Err: assert.AnError}.Code())
	assert.True(t, invoices.BulkOutcome{InvoiceID: "a"}.OK())
}
