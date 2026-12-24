package incomingread

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/recognize"
)

// A price read to 4 decimals stays so, and one worked out from the line's
// total over its quantity keeps 4 decimals: the amount is then the total.
func TestPropose_LinesKeep4DecimalsOfThePrice(t *testing.T) {
	e := recognize.Extraction{
		Kind: sure(recognize.KindPurchaseInvoice), PricesInclTax: sure(true), TotalInclTax: sure(recognize.Amount(7563 + 1000)),
		Lines: []recognize.Line{
			{Description: "Diesel", Quantity: sure("40.25"), Price: sure(recognize.Amount(188)), PriceE4: 18790, TaxRate: sure("21")},
			{Description: "Gas", Quantity: sure("3"), Total: sure(recognize.Amount(1000)), TaxRate: sure("21")},
		},
	}

	p := propose(e, proposalInput{kind: incoming.PurchaseInvoice, codes: codes()})

	require.True(t, p.Lines.Set)
	require.Len(t, p.Lines.V, 2)
	assert.Equal(t, int64(18790), p.Lines.V[0].UnitPriceE4())
	assert.Equal(t, int64(7563), p.Lines.V[0].Amount())
	assert.Equal(t, int64(33333), p.Lines.V[1].UnitPriceE4(), "10.00 / 3")
	assert.Equal(t, int64(1000), p.Lines.V[1].Amount(), "3 x 3.3333 is the total read")

	e.Lines = []recognize.Line{{Description: "Diesel", Quantity: sure("40.25"), Total: sure(recognize.Amount(7563)), TaxRate: sure("21")}}
	p = propose(e, proposalInput{kind: incoming.PurchaseInvoice, codes: codes()})
	assert.Equal(t, int64(18790), p.Lines.V[0].UnitPriceE4(), "75.63 / 40.25 = 1.87901")
}
