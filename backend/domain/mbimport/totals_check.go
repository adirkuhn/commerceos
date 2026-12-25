package mbimport

import (
	"sort"
	"strconv"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// The check of the sales invoices imported before #301, whose lines were
// worked out from a unit price rounded to the cent: each is read in
// Moneybird again and compared with what it charged (Charged.Charges).

// TotalStatus is what the check found an imported invoice to be, when its
// total (or net or VAT) is not, or may not be, Moneybird's.
type TotalStatus string

const (
	// TotalCorrect: Moneybird's amounts are known and differ; applying
	// the check corrects the invoice to them.
	TotalCorrect TotalStatus = "correct"
	// TotalFiled: booked in a closed year or filed VAT period. Never
	// changed; listed for the shop to decide, with the difference in
	// turnover and VAT when known.
	TotalFiled TotalStatus = "filed"
	// TotalNotConnected: the shop has no Moneybird token (or Moneybird
	// refuses it), so the record cannot be read; TotalNotFound: Moneybird
	// has no such record any more. TotalCheckByHand: the record was read
	// but its lines are not the invoice's (changed here), or do not come
	// to Moneybird's own total. For these three the shop may type the
	// right total from the PDF (TypedCharges).
	TotalNotConnected TotalStatus = "not_connected"
	TotalNotFound     TotalStatus = "not_found"
	TotalCheckByHand  TotalStatus = "check_by_hand"
)

// Typeable says the shop may type the invoice's right total in.
func (s TotalStatus) Typeable() bool {
	return s == TotalNotConnected || s == TotalNotFound || s == TotalCheckByHand
}

// TotalStatusOf is an imported invoice's status: connected, whether its
// record was read (found), its lines match the record and come to its
// total (fits), and whether it is booked in a filed period. Filed comes
// first: such an invoice is never changed, whatever else is known.
func TotalStatusOf(connected, found, fits, filed bool) TotalStatus {
	switch {
	case filed:
		return TotalFiled
	case !connected:
		return TotalNotConnected
	case !found:
		return TotalNotFound
	case !fits:
		return TotalCheckByHand
	}
	return TotalCorrect
}

var (
	// ErrTypedPerRate: an invoice of more than one VAT rate needs the
	// total of each rate typed; its total alone does not say how much
	// VAT it charged.
	ErrTypedPerRate = errs.New("MONEYBIRD_IMPORT_TYPED_PER_RATE", "the invoice has more than one VAT rate: type the total of each rate")
	// ErrTypedRates: the rates typed are not the invoice's, or do not add
	// up to its total.
	ErrTypedRates = errs.New("MONEYBIRD_IMPORT_TYPED_RATES", "the totals per VAT rate must be one for each rate of the invoice and add up to its total")
	// ErrTypedNotRounding: the total typed is further from the invoice's
	// lines than rounding goes (a cent per line, plus one); it is not
	// this mistake, and is not put on the lines.
	ErrTypedNotRounding = errs.New("MONEYBIRD_IMPORT_TYPED_NOT_ROUNDING", "the total typed differs from the invoice's lines by more than rounding: check the invoice")
)

// TypedLine is a line of an invoice here, for a total typed in: its
// amount as shown (incl. VAT when the invoice's prices are), in cents,
// and its VAT rate in basis points.
type TypedLine struct {
	AmountMinor int64
	RateBP      int
}

// TypedCharges are the lines' amounts for the right total typed from the
// invoice's PDF: gross, and with more than one VAT rate the gross of each
// (perRate, by rate in basis points; may be nil with one rate). Each
// rate's VAT is worked out on its gross, and the cents spread over its
// lines by the rules Moneybird's own amounts are (Charged.Charges): only
// a difference of rounding is taken.
func TypedCharges(lines []TypedLine, pricesIncludeTax bool, gross int64, perRate map[int]int64) (Charges, error) {
	var rates []int
	seen := map[int]bool{}
	for _, l := range lines {
		if !seen[l.RateBP] {
			seen[l.RateBP] = true
			rates = append(rates, l.RateBP)
		}
	}
	if len(perRate) == 0 {
		if len(rates) > 1 {
			return Charges{}, ErrTypedPerRate
		}
		perRate = map[int]int64{}
		if len(rates) == 1 {
			perRate[rates[0]] = gross
		}
	}
	var sum int64
	for rate, g := range perRate {
		if !seen[rate] {
			return Charges{}, ErrTypedRates
		}
		sum += g
	}
	if len(perRate) != len(rates) || sum != gross {
		return Charges{}, ErrTypedRates
	}
	c := Charged{PricesIncludeTax: pricesIncludeTax, TotalInclTax: Decimal(cents(gross))}
	for _, l := range lines {
		id := ID(strconv.Itoa(l.RateBP))
		c.Details = append(c.Details, Detail{TaxRateID: &id, AmountDecimal: "1", Price: Decimal(cents(l.AmountMinor))})
		c.Rates = append(c.Rates, l.RateBP)
	}
	sort.Ints(rates)
	for _, rate := range rates {
		g := perRate[rate]
		vat := roundDiv(g*int64(rate), int64(10000+rate))
		c.TaxTotals = append(c.TaxTotals, TaxTotal{TaxRateID: ID(strconv.Itoa(rate)), Taxable: Decimal(cents(g - vat)), Tax: Decimal(cents(vat))})
	}
	got, err := c.Charges()
	if err != nil {
		return Charges{}, err
	}
	if got.Differs() {
		return Charges{}, ErrTypedNotRounding
	}
	return got, nil
}

// roundDiv divides, rounding half away from zero.
func roundDiv(n, d int64) int64 {
	if (n < 0) != (d < 0) {
		return -((abs64(n) + abs64(d)/2) / abs64(d))
	}
	return (abs64(n) + abs64(d)/2) / abs64(d)
}
