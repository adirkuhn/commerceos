package mbimport_test

import (
	"fmt"
	"math/big"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

func rid(s string) *mbimport.ID { id := mbimport.ID(s); return &id }

// The example of #301: 4 x 1.3625 incl. 9% is 5.45 in Moneybird, not the
// 5.44 of 4 x 1.36.
func TestCharges_keep_moneybirds_amounts(t *testing.T) {
	c := mbimport.Charged{PricesIncludeTax: true, Rates: []int{900}, TotalInclTax: "5.45",
		Details:   []mbimport.Detail{{TaxRateID: rid("9"), AmountDecimal: "4", Price: "1.3625", TotalExclTaxWithDiscount: "5.0"}},
		TaxTotals: []mbimport.TaxTotal{{TaxRateID: "9", Taxable: "5.0", Tax: "0.45"}}}
	got, err := c.Charges()
	require.NoError(t, err)
	assert.Equal(t, []mbimport.Charge{{Net: 500, VAT: 45}}, got.Lines)
	assert.False(t, got.Differs())
}

// Records without the line totals and VAT totals (older ones) are worked
// out from quantity x the unrounded price, VAT on each rate's total.
func TestCharges_without_moneybirds_totals_use_the_unrounded_price(t *testing.T) {
	incl := mbimport.Charged{PricesIncludeTax: true, Rates: []int{900},
		Details: []mbimport.Detail{{TaxRateID: rid("9"), AmountDecimal: "4", Price: "1.3625"}}}
	got, err := incl.Charges()
	require.NoError(t, err)
	assert.Equal(t, []mbimport.Charge{{Net: 500, VAT: 45}}, got.Lines)
	assert.False(t, got.Differs(), "nothing to compare with")

	excl := mbimport.Charged{Rates: []int{2100, 2100}, Discount: "10",
		Details: []mbimport.Detail{{TaxRateID: rid("21"), AmountDecimal: "3", Price: "0.333333"}, {TaxRateID: rid("21"), AmountDecimal: "2.5", Price: "4"}}}
	got, err = excl.Charges()
	require.NoError(t, err)
	// 0.8999991 + 9.0 = 9.8999991 -> 9.90; VAT 21% of 9.90 = 2.079 -> 2.08.
	assert.Equal(t, []mbimport.Charge{{Net: 90, VAT: 19}, {Net: 900, VAT: 189}}, got.Lines)
}

// A cent the rounding of single lines leaves goes to the largest line of
// its rate.
func TestCharges_put_the_leftover_cent_on_the_largest_line(t *testing.T) {
	c := mbimport.Charged{Rates: []int{0, 0}, TotalInclTax: "1.45",
		Details:   []mbimport.Detail{{TaxRateID: rid("0"), TotalExclTaxWithDiscount: "0.335"}, {TaxRateID: rid("0"), TotalExclTaxWithDiscount: "1.115"}},
		TaxTotals: []mbimport.TaxTotal{{TaxRateID: "0", Taxable: "1.45", Tax: "0"}}}
	got, err := c.Charges()
	require.NoError(t, err)
	assert.Equal(t, []mbimport.Charge{{Net: 34, VAT: 0}, {Net: 111, VAT: 0}}, got.Lines)
	assert.False(t, got.Differs())
}

// A credit note's amounts are negative, rounded the same way.
func TestCharges_of_a_credit_note(t *testing.T) {
	c := mbimport.Charged{PricesIncludeTax: true, Rates: []int{900}, TotalInclTax: "-5.45",
		Details:   []mbimport.Detail{{TaxRateID: rid("9"), AmountDecimal: "-4", Price: "1.3625", TotalExclTaxWithDiscount: "-5.0"}},
		TaxTotals: []mbimport.TaxTotal{{TaxRateID: "9", Taxable: "-5.0", Tax: "-0.45"}}}
	got, err := c.Charges()
	require.NoError(t, err)
	assert.Equal(t, []mbimport.Charge{{Net: -500, VAT: -45}}, got.Lines)
	assert.False(t, got.Differs())
}

// A rate Moneybird lists no VAT total for: none at 0%, else worked out
// from its rate.
func TestCharges_of_a_rate_without_a_vat_total(t *testing.T) {
	c := mbimport.Charged{Rates: []int{2100, 0, 900}, TotalInclTax: "24.00",
		Details: []mbimport.Detail{{TaxRateID: rid("21"), TotalExclTaxWithDiscount: "10"}, {TaxRateID: rid("0"), TotalExclTaxWithDiscount: "1"},
			{TaxRateID: rid("9"), TotalExclTaxWithDiscount: "10"}},
		TaxTotals: []mbimport.TaxTotal{{TaxRateID: "21", Taxable: "10", Tax: "2.10"}}}
	got, err := c.Charges()
	require.NoError(t, err)
	assert.Equal(t, []mbimport.Charge{{Net: 1000, VAT: 210}, {Net: 100, VAT: 0}, {Net: 1000, VAT: 90}}, got.Lines)
	assert.False(t, got.Differs())
}

// What the lines can't come to by rounding is not forced onto them: the
// difference stays, to be listed.
func TestCharges_that_still_differ(t *testing.T) {
	c := mbimport.Charged{Rates: []int{2100}, TotalInclTax: "12.10",
		Details:   []mbimport.Detail{{TaxRateID: rid("21"), TotalExclTaxWithDiscount: "5"}},
		TaxTotals: []mbimport.TaxTotal{{TaxRateID: "21", Taxable: "10", Tax: "2.10"}}}
	got, err := c.Charges()
	require.NoError(t, err)
	assert.Equal(t, []mbimport.Charge{{Net: 500, VAT: 105}}, got.Lines)
	assert.True(t, got.Differs())
	assert.Equal(t, "the lines come to 6.05, Moneybird's total is 12.10", got.Difference())

	_, err = mbimport.Charged{Details: []mbimport.Detail{{TotalExclTaxWithDiscount: "ten"}}, Rates: []int{0}}.Charges()
	assert.ErrorIs(t, err, mbimport.ErrNotAnAmount)
}

// moneybird works out a document as Moneybird does: each line's net after
// discount unrounded, VAT per rate on the rate's total (prices incl. VAT:
// on the rate's gross), the total the sum of the rates.
type moneybird struct {
	details []mbimport.Detail
	rates   []int
	totals  []mbimport.TaxTotal
	incl    string
}

func ratText(r *big.Rat) string { return r.FloatString(10) }

func roundCents(r *big.Rat) *big.Rat {
	c := new(big.Rat).Mul(r, big.NewRat(100, 1))
	n, d := c.Num(), c.Denom()
	q, m := new(big.Int).QuoRem(n, d, new(big.Int))
	if new(big.Int).Mul(new(big.Int).Abs(m), big.NewInt(2)).Cmp(d) >= 0 {
		if n.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return new(big.Rat).SetFrac(q, big.NewInt(100))
}

func generated(rng *rand.Rand, inclTax bool) moneybird {
	rateOf := map[string]int{"0": 0, "9": 900, "21": 2100}
	ids := []string{"0", "9", "21"}
	discount := []int64{0, 5, 125}[rng.Intn(3)] // per mille
	off := new(big.Rat).Sub(big.NewRat(1, 1), big.NewRat(discount, 1000))
	var mb moneybird
	gross, net := map[string]*big.Rat{}, map[string]*big.Rat{}
	var order []string
	for n := 1 + rng.Intn(8); n > 0; n-- {
		id := ids[rng.Intn(len(ids))]
		r := big.NewRat(int64(rateOf[id]), 10000)
		qty := big.NewRat(int64(1+rng.Intn(50000)), 1000)
		if rng.Intn(5) == 0 {
			qty.Neg(qty)
		}
		price := big.NewRat(int64(rng.Intn(100_000_000)), 1_000_000)
		amount := new(big.Rat).Mul(new(big.Rat).Mul(qty, price), off)
		lineNet := amount
		if inclTax {
			lineNet = new(big.Rat).Quo(amount, new(big.Rat).Add(big.NewRat(1, 1), r))
		}
		if _, ok := net[id]; !ok {
			order = append(order, id)
			net[id], gross[id] = new(big.Rat), new(big.Rat)
		}
		net[id].Add(net[id], lineNet)
		gross[id].Add(gross[id], amount)
		mb.details = append(mb.details, mbimport.Detail{TaxRateID: rid(id), AmountDecimal: mbimport.Decimal(qty.FloatString(3)),
			Price: mbimport.Decimal(price.FloatString(6)), TotalExclTaxWithDiscount: mbimport.Decimal(ratText(lineNet))})
		mb.rates = append(mb.rates, rateOf[id])
	}
	total := new(big.Rat)
	for _, id := range order {
		r := big.NewRat(int64(rateOf[id]), 10000)
		var taxable, tax *big.Rat
		if inclTax {
			g := roundCents(gross[id])
			tax = roundCents(new(big.Rat).Quo(new(big.Rat).Mul(g, r), new(big.Rat).Add(big.NewRat(1, 1), r)))
			taxable = new(big.Rat).Sub(g, tax)
		} else {
			taxable = roundCents(net[id])
			tax = roundCents(new(big.Rat).Mul(taxable, r))
		}
		mb.totals = append(mb.totals, mbimport.TaxTotal{TaxRateID: mbimport.ID(id), Taxable: mbimport.Decimal(taxable.FloatString(2)), Tax: mbimport.Decimal(tax.FloatString(2))})
		total.Add(total, taxable).Add(total, tax)
	}
	mb.incl = total.FloatString(2)
	return mb
}

// Generated documents of up to 6 decimals, quantities with decimals,
// prices incl. and excl. VAT, several rates, discounts and negative lines:
// net, VAT and total come to Moneybird's every time, rate by rate.
func TestCharges_of_generated_documents_equal_moneybirds(t *testing.T) {
	rng := rand.New(rand.NewSource(301))
	for i := 0; i < 2000; i++ {
		inclTax := i%2 == 0
		mb := generated(rng, inclTax)
		c := mbimport.Charged{Details: mb.details, Rates: mb.rates, TaxTotals: mb.totals, PricesIncludeTax: inclTax, TotalInclTax: mbimport.Decimal(mb.incl)}
		got, err := c.Charges()
		require.NoError(t, err)
		msg := fmt.Sprintf("document %d: %+v", i, mb)
		require.False(t, got.Differs(), msg+" "+got.Difference())
		byRate := map[mbimport.ID][2]int64{}
		for j, l := range got.Lines {
			s := byRate[*mb.details[j].TaxRateID]
			byRate[*mb.details[j].TaxRateID] = [2]int64{s[0] + l.Net, s[1] + l.VAT}
		}
		for _, tt := range mb.totals {
			taxable, _ := mbimport.Minor(tt.Taxable)
			tax, _ := mbimport.Minor(tt.Tax)
			require.Equal(t, [2]int64{taxable, tax}, byRate[tt.TaxRateID], msg)
		}
		want, _ := mbimport.Minor(mbimport.Decimal(mb.incl))
		require.Equal(t, want, got.Net+got.VAT, msg)
	}
}
