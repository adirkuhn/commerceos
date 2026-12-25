package mbimport

import (
	"fmt"
	"math/big"
)

// Charged is a sales document as Moneybird charged it (a sales invoice, a
// credit note, a sale invoiced elsewhere), read for each line's net and
// VAT in cents: Moneybird keeps prices with up to six decimals and works
// VAT out on each rate's total, so quantity x a price rounded to the cent
// is not what it charged (#301).
type Charged struct {
	Details []Detail
	// Rates are the VAT rates of Details' lines in basis points, one for
	// each, as the line is charged here (its VAT code's rate).
	Rates []int
	// TaxTotals are Moneybird's amounts per tax rate; none in older
	// records.
	TaxTotals        []TaxTotal
	PricesIncludeTax bool
	// Discount is a discount in percent on the whole document. Only a line
	// without its own total needs it: that total is after discount.
	Discount Decimal
	// TotalInclTax is Moneybird's total, to check the lines against; ""
	// when not known.
	TotalInclTax Decimal
}

// Charge is a line's net and VAT, in cents.
type Charge struct{ Net, VAT int64 }

// Charges are the lines' amounts with their sums, and Moneybird's total
// to check them against.
type Charges struct {
	Lines    []Charge
	Net, VAT int64
	// Want is Moneybird's total incl. VAT when HasWant.
	Want    int64
	HasWant bool
}

// Differs says the lines do not come to Moneybird's total.
func (c Charges) Differs() bool { return c.HasWant && c.Net+c.VAT != c.Want }

// Difference tells how the lines and Moneybird's total differ, for the
// import's problems; "" when they don't.
func (c Charges) Difference() string {
	if !c.Differs() {
		return ""
	}
	return fmt.Sprintf("the lines come to %s, Moneybird's total is %s", cents(c.Net+c.VAT), cents(c.Want))
}

func cents(n int64) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
}

// chargedLine is a line's unrounded amounts: its net, and its gross when
// it was read from a price incl. VAT (nil otherwise).
type chargedLine struct{ net, gross *big.Rat }

// Charges works out each line's net and VAT so that they come to what
// Moneybird charged:
//
//   - A line's net is Moneybird's own (TotalExclTaxWithDiscount); a line
//     without it is quantity x its unrounded price, less the discount
//     (with prices incl. VAT: that gross less its rate's VAT).
//   - The lines of one tax rate come to that rate's taxable amount and
//     VAT in TaxTotals, to the cent: each line is rounded, and the cents
//     the rounding leaves go to the line of the largest net (by absolute
//     value). A rate TaxTotals does not list is worked out as Moneybird
//     does: VAT on the rate's total net (prices incl. VAT: on its total
//     gross), none at 0%.
//   - Only rounding is put right this way: when a rate's amounts differ
//     from its lines by more cents than it has lines (plus one), the lines
//     keep their own amounts, and Differs says the total is not
//     Moneybird's.
//
// Negative lines and credit notes round the same way, half away from
// zero.
func (c Charged) Charges() (Charges, error) {
	lines := make([]chargedLine, len(c.Details))
	discount, hasDiscount, err := ratOf(c.Discount)
	if err != nil {
		return Charges{}, err
	}
	var order []ID
	group := map[ID][]int{}
	for i, d := range c.Details {
		if lines[i], err = c.line(d, c.rate(i), discount, hasDiscount); err != nil {
			return Charges{}, err
		}
		id := Ref(d.TaxRateID)
		if _, ok := group[id]; !ok {
			order = append(order, id)
		}
		group[id] = append(group[id], i)
	}
	totals := map[ID][2]int64{}
	for _, t := range c.TaxTotals {
		taxable, err := Minor(t.Taxable)
		if err != nil {
			return Charges{}, err
		}
		tax, err := Minor(t.Tax)
		if err != nil {
			return Charges{}, err
		}
		s := totals[t.TaxRateID]
		totals[t.TaxRateID] = [2]int64{s[0] + taxable, s[1] + tax}
	}
	out := Charges{Lines: make([]Charge, len(c.Details))}
	for _, id := range order {
		idx := group[id]
		rate := big.NewRat(int64(c.rate(idx[0])), 10000)
		net, vat, err := rateTotals(lines, idx, rate, totals, id)
		if err != nil {
			return Charges{}, err
		}
		nets, vats := make([]*big.Rat, len(idx)), make([]*big.Rat, len(idx))
		for k, i := range idx {
			nets[k] = lines[i].net
			vats[k] = new(big.Rat).Mul(lines[i].net, rate)
		}
		n, err := fitted(nets, nets, net)
		if err != nil {
			return Charges{}, err
		}
		v, err := fitted(vats, nets, vat)
		if err != nil {
			return Charges{}, err
		}
		for k, i := range idx {
			out.Lines[i] = Charge{Net: n[k], VAT: v[k]}
			out.Net += n[k]
			out.VAT += v[k]
		}
	}
	if want, ok, err := ratOf(c.TotalInclTax); err != nil {
		return Charges{}, err
	} else if ok {
		if out.Want, err = rounded(want.Mul(want, big.NewRat(100, 1))); err != nil {
			return Charges{}, err
		}
		out.HasWant = true
	}
	return out, nil
}

func (c Charged) rate(i int) int {
	if i < len(c.Rates) {
		return c.Rates[i]
	}
	return 0
}

// line reads a line's unrounded net (and gross, see chargedLine) in
// cents.
func (c Charged) line(d Detail, rateBP int, discount *big.Rat, hasDiscount bool) (chargedLine, error) {
	hundred := big.NewRat(100, 1)
	if net, ok, err := ratOf(d.TotalExclTaxWithDiscount); err != nil || ok {
		if err != nil {
			return chargedLine{}, err
		}
		return chargedLine{net: net.Mul(net, hundred)}, nil
	}
	qty, ok, err := ratOf(d.AmountDecimal)
	if err != nil {
		return chargedLine{}, err
	}
	if !ok {
		qty = big.NewRat(1, 1)
	}
	price, ok, err := ratOf(d.Price)
	if err != nil {
		return chargedLine{}, err
	}
	if !ok {
		price = new(big.Rat)
	}
	amount := new(big.Rat).Mul(qty, price)
	amount.Mul(amount, hundred)
	if hasDiscount {
		amount.Mul(amount, new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).Quo(discount, hundred)))
	}
	if !c.PricesIncludeTax {
		return chargedLine{net: amount}, nil
	}
	net := new(big.Rat).Quo(amount, new(big.Rat).Add(big.NewRat(1, 1), big.NewRat(int64(rateBP), 10000)))
	return chargedLine{net: net, gross: amount}, nil
}

// rateTotals are a rate's net and VAT in cents: Moneybird's when listed,
// else worked out from its lines (see Charges).
func rateTotals(lines []chargedLine, idx []int, rate *big.Rat, totals map[ID][2]int64, id ID) (int64, int64, error) {
	if t, ok := totals[id]; ok {
		return t[0], t[1], nil
	}
	net, gross, allGross := new(big.Rat), new(big.Rat), true
	for _, i := range idx {
		net.Add(net, lines[i].net)
		if lines[i].gross == nil {
			allGross = false
		} else {
			gross.Add(gross, lines[i].gross)
		}
	}
	if allGross {
		g, err := rounded(gross)
		if err != nil {
			return 0, 0, err
		}
		v := new(big.Rat).Mul(new(big.Rat).SetInt64(g), rate)
		vat, err := rounded(v.Quo(v, new(big.Rat).Add(big.NewRat(1, 1), rate)))
		return g - vat, vat, err
	}
	n, err := rounded(net)
	if err != nil {
		return 0, 0, err
	}
	vat, err := rounded(new(big.Rat).Mul(new(big.Rat).SetInt64(n), rate))
	return n, vat, err
}

// fitted rounds amounts (cents, unrounded) and puts the cents left to
// want on the line of the largest net, when they are rounding: at most
// one per line, plus one.
func fitted(amounts, nets []*big.Rat, want int64) ([]int64, error) {
	out := make([]int64, len(amounts))
	var sum int64
	largest := 0
	for k, a := range amounts {
		n, err := rounded(a)
		if err != nil {
			return nil, err
		}
		out[k] = n
		sum += n
		if new(big.Rat).Abs(nets[k]).Cmp(new(big.Rat).Abs(nets[largest])) > 0 {
			largest = k
		}
	}
	if left := want - sum; left != 0 && abs64(left) <= int64(len(amounts))+1 {
		out[largest] += left
	}
	return out, nil
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
