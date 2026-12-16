package vat

// SoldLine is what a sold order line says about its VAT: the amounts the
// channel charged, and the codes its product and the channel's tax class
// point at. Amounts are in minor units, Net without the tax.
type SoldLine struct {
	Net, Tax int64
	// Quantity is how many units were priced; each may carry its own
	// rounding.
	Quantity int64
	// TaxKnown is false when the channel does not say what tax it charged
	// (bol.com): Tax is then meaningless.
	TaxKnown bool
	// ClassCodeID is the code the channel's tax class is linked to; nil
	// when the line has no class or it is not linked.
	ClassCodeID *string
	// ProductCodeID is the product's own code; nil when it has none.
	ProductCodeID *string
}

// SalesCodes picks a sold line's VAT code from a shop's codes. Built once
// per order (or batch) from one read of the codes.
type SalesCodes struct {
	byID map[string]Code
	// home are the active sales codes of the shop's own country, best
	// first (see better).
	home []Code
	def  *Code
	// rates are every code's rate, any kind or state: what a line already
	// coded is taxed at.
	rates map[string]int
}

// NewSalesCodes takes the shop's codes in their order (Repository.List).
func NewSalesCodes(codes []Code) SalesCodes {
	s := SalesCodes{byID: map[string]Code{}, rates: map[string]int{}}
	for _, c := range codes {
		s.rates[c.ID] = c.RateBasisPoints
		if c.Kind != Sales || !c.Active {
			continue
		}
		s.byID[c.ID] = c
		if c.IsDefault {
			d := c
			s.def = &d
		}
		if c.Country == "" {
			s.home = append(s.home, c)
		}
	}
	// Stable insertion sort: the codes' own order breaks ties.
	for i := 1; i < len(s.home); i++ {
		for j := i; j > 0 && better(s.home[j], s.home[j-1]); j-- {
			s.home[j], s.home[j-1] = s.home[j-1], s.home[j]
		}
	}
	return s
}

// better says whether a is preferred to b at the same rate: a code that
// reports to a VAT return box before one that does not, then the default.
func better(a, b Code) bool {
	if (len(a.Boxes) > 0) != (len(b.Boxes) > 0) {
		return len(a.Boxes) > 0
	}
	return a.IsDefault && !b.IsDefault
}

// Uses says whether the shop has any active sales code at all; a shop
// without one does not keep VAT codes.
func (s SalesCodes) Uses() bool { return len(s.byID) > 0 }

// Rate is the rate of the shop's code id; ok is false when the shop has
// no such code.
func (s SalesCodes) Rate(id string) (rate int, ok bool) {
	rate, ok = s.rates[id]
	return rate, ok
}

// AtRate is the best home sales code at rate.
func (s SalesCodes) AtRate(rate int) (Code, bool) {
	for _, c := range s.home {
		if c.RateBasisPoints == rate {
			return c, true
		}
	}
	return Code{}, false
}

// For is the code a sold line carries; ok is false when none fits.
//
//   - A line that charged nothing (or whose tax is not known): the
//     product's code, else the class's, else the shop's default.
//   - Otherwise the class's code, then the product's, when its rate is
//     what was charged; else the home sales code nearest the rate charged,
//     within cent rounding (Charges). An OSS code is never picked by rate
//     alone: the rate does not tell the country.
func (s SalesCodes) For(l SoldLine) (string, bool) {
	if !l.TaxKnown || (l.Net == 0 && l.Tax == 0) {
		for _, id := range []*string{l.ProductCodeID, l.ClassCodeID} {
			if c, ok := s.known(id); ok {
				return c.ID, true
			}
		}
		if s.def != nil {
			return s.def.ID, true
		}
		return "", false
	}
	for _, id := range []*string{l.ClassCodeID, l.ProductCodeID} {
		if c, ok := s.known(id); ok && Charges(c.RateBasisPoints, l.Net, l.Tax, l.Quantity) {
			return c.ID, true
		}
	}
	var best *Code
	var bestOff int64
	for i, c := range s.home {
		if !Charges(c.RateBasisPoints, l.Net, l.Tax, l.Quantity) {
			continue
		}
		if off := offBy(c.RateBasisPoints, l.Net, l.Tax); best == nil || off < bestOff {
			best, bestOff = &s.home[i], off
		}
	}
	if best == nil {
		return "", false
	}
	return best.ID, true
}

func (s SalesCodes) known(id *string) (Code, bool) {
	if id == nil {
		return Code{}, false
	}
	c, ok := s.byID[*id]
	return c, ok
}

// offBy is how far tax is from rate on net, in ten-thousandths of a minor
// unit.
func offBy(rate int, net, tax int64) int64 {
	d := tax*10000 - int64(rate)*net
	if d < 0 {
		return -d
	}
	return d
}

// roundingPerUnit is how far, in ten-thousandths of a minor unit, the tax
// on one unit may be off its rate by rounding alone: the net, the tax and
// the price the customer sees are each rounded to the cent (±0.5 cent
// each), and a tax worked out as price minus net carries all three. So
// €0.44 + 9% sold at €0.49 (tax €0.05, 1.04 cents above 9%) is still 9%,
// while 19% is never mistaken for 21% on anything over €0.75 a unit.
const roundingPerUnit = 15000

// Charges says whether a line of quantity units charging tax on net is at
// rate, allowing for cent rounding on each unit.
func Charges(rate int, net, tax, quantity int64) bool {
	if quantity < 1 {
		quantity = 1
	}
	return offBy(rate, net, tax) <= roundingPerUnit*quantity
}

// Untaxed says the channel priced the line but charged no VAT on it.
func (l SoldLine) Untaxed() bool { return l.TaxKnown && l.Tax == 0 && l.Net > 0 }

// ForUntaxed is the code of an Untaxed line from a channel that always
// owes VAT (a till in the shop): the product's own code, whatever its
// rate (a product coded 0% or exempt is a choice made on it), else the
// shop's default. A 0% charge there means the channel lacks the product's
// tax setting, not a zero-rated sale. ok is false when neither is known.
func (s SalesCodes) ForUntaxed(l SoldLine) (Code, bool) {
	if c, ok := s.known(l.ProductCodeID); ok {
		return c, true
	}
	if s.def != nil {
		return *s.def, true
	}
	return Code{}, false
}
