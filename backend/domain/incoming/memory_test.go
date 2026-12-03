package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestDescriptionKey(t *testing.T) {
	assert.Equal(t, "diesel", incoming.DescriptionKey("Diesel 42,1 L 12-03"))
	assert.Equal(t, incoming.DescriptionKey("diesel 38,0 l 14-04"), incoming.DescriptionKey("Diesel 42,1 L 12-03"))
	assert.Equal(t, "", incoming.DescriptionKey("12-03 / 4"))
}

func TestLessons_LearnsLinesAndTheUsualCategory(t *testing.T) {
	big, small := line("Office chair", 1000, 30000, 2100), line("Delivery 3x", 1000, 500, 2100)
	big.LedgerAccountID, small.LedgerAccountID = str("acc-furniture"), str("acc-shipping")
	d := booked(t, big, small, line("No category", 1000, 100, 2100))
	d.Lines[2].VATCodeID, d.Lines[2].LedgerAccountID = nil, nil

	got := d.Lessons()

	require.Len(t, got, 3)
	assert.Equal(t, "office chair", got[0].DescriptionKey)
	assert.Equal(t, "delivery", got[1].DescriptionKey)
	assert.Equal(t, "", got[2].DescriptionKey)
	assert.Equal(t, "acc-furniture", *got[2].LedgerAccountID, "the largest share is the usual")
	assert.Equal(t, "doc-1", got[2].DocumentID)
	assert.Equal(t, "sup-1", got[2].SupplierID)
}

func TestLessons_OnlyFromABookedPayableDocumentWithASupplier(t *testing.T) {
	assert.Empty(t, draft(t, incoming.PurchaseInvoice, line("a", 1000, 100, 2100)).Lessons())
	d := booked(t, line("a", 1000, 100, 2100))
	d.SupplierID = nil
	assert.Empty(t, d.Lessons())
}

func TestSupplierMemory_FillsOnlyEmptyCategories(t *testing.T) {
	m := incoming.SupplierMemory{
		Usual: &incoming.Remembered{LedgerAccountID: str("acc-usual"), DocumentID: "doc-a"},
		Lines: map[string]incoming.Remembered{"diesel": {LedgerAccountID: str("acc-fuel"), VATCodeID: str("vat-21"), DocumentID: "doc-b"}},
	}
	mine := line("Other", 1000, 100, 0)
	mine.LedgerAccountID, mine.VATCodeID = str("acc-mine"), nil
	fuel := line("Diesel 40 L", 1000, 100, 0)
	fuel.VATCodeID = nil

	got, from, ok := m.Fill([]incoming.Line{mine, fuel, {Description: "Coffee"}})

	assert.True(t, ok)
	assert.Equal(t, "acc-mine", *got[0].LedgerAccountID)
	assert.Equal(t, "acc-fuel", *got[1].LedgerAccountID)
	assert.Equal(t, "vat-21", *got[1].VATCodeID)
	assert.Equal(t, "acc-usual", *got[2].LedgerAccountID)
	assert.NotEmpty(t, from)
	_, _, ok = incoming.SupplierMemory{}.Fill([]incoming.Line{{Description: "x"}})
	assert.False(t, ok)
}
