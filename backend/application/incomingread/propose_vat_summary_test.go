package incomingread

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/recognize"
)

// A VAT summary far from the total read is no reading of the lines: one
// row of an item table taken for it would be booked as the whole invoice.
// The draft gets one unsure line of the total instead (#286).
func TestPropose_AVATSummaryThatContradictsTheTotalIsNoLines(t *testing.T) {
	e := recognize.Extraction{
		Kind:         sure(recognize.KindPurchaseInvoice),
		TotalInclTax: unsure(recognize.Amount(126929)), TotalExclTax: unsure(recognize.Amount(121000)),
		VAT: []recognize.VAT{{Rate: "21", Taxable: 2000, Tax: 420}},
	}

	p := propose(e, proposalInput{kind: incoming.PurchaseInvoice, codes: codes()})

	require.Len(t, p.Lines.V, 1)
	assert.Equal(t, int64(126929), p.Lines.V[0].UnitPriceMinor)
	assert.True(t, p.PricesIncludeTax.V)
	assert.Equal(t, incoming.MarkUnsure, p.Lines.Mark)
	assert.Empty(t, p.Origins[incoming.FieldLines].Reason, "the line is not made of the VAT summary")
}

// Only the total excl. VAT read: the summary must make it too.
func TestPropose_AVATSummaryThatContradictsTheTotalExclIsNoLines(t *testing.T) {
	e := recognize.Extraction{
		TotalExclTax: unsure(recognize.Amount(104900)),
		VAT:          []recognize.VAT{{Rate: "21", Taxable: 2000, Tax: 420}},
	}

	p := propose(e, proposalInput{kind: incoming.PurchaseInvoice, codes: codes()})

	assert.False(t, p.Lines.Set, "no total incl. VAT to fall back on")
}
