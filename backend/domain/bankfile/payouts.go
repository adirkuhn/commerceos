package bankfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A payment provider (Stripe, Revolut) pays what it collected out to the
// bank in payouts. Its payout report lists, per payout, every movement the
// payout settles: the payments, the refunds and chargebacks, the fees it
// kept. ParsePayouts reads Stripe's report; ParseMappedPayouts any other
// provider's CSV with the shop's column mapping.

// The payout report formats.
const (
	// StripePayouts is Stripe's itemized payout reconciliation report
	// (payout_reconciliation.itemized).
	StripePayouts Format = "stripe_payouts"
)

// PayoutKind is what a movement in a payout is.
type PayoutKind string

const (
	PayoutCharge  PayoutKind = "charge"
	PayoutRefund  PayoutKind = "refund"
	PayoutDispute PayoutKind = "dispute"
	PayoutFee     PayoutKind = "fee"
	PayoutOther   PayoutKind = "other"
)

// Payout is one payout of a provider with the movements it settles.
type Payout struct {
	// ID is the provider's own id of the payout.
	ID string
	// Date is the day the payout left the provider's balance.
	Date     time.Time
	Currency string
	Lines    []PayoutLine
	// Incomplete: the report holds only part of the movements the payout
	// paid out (a Revolut statement starting in the middle of one).
	Incomplete bool
}

// PayoutLine is one movement a payout settles. Gross is what it did to
// the balance before fees (negative for a refund, a chargeback or a fee
// charged on its own); Fee is what the provider kept on it (positive when
// charged), so the movement adds Gross - Fee to the payout.
type PayoutLine struct {
	// ID is the provider's id of the movement, or for a mapped CSV a key
	// worked out from the row, the same on every reading.
	ID          string
	Kind        PayoutKind
	Date        time.Time
	Gross       int64
	Fee         int64
	Currency    string
	Description string
	// PaymentRef is the provider's id of the payment the movement is
	// about (a PaymentIntent, an order), ChargeRef its charge's: either
	// may be empty.
	PaymentRef string
	ChargeRef  string
}

// isStripePayouts recognises Stripe's itemized payout report by its
// header.
func isStripePayouts(data []byte) bool {
	first, _, _ := bytes.Cut(data, []byte("\n"))
	return bytes.Contains(first, []byte("automatic_payout_id")) && bytes.Contains(first, []byte("balance_transaction_id"))
}

// stripeCategories maps Stripe's reporting categories onto payout kinds;
// the rest are other movements. The payout itself is left out. A failed
// refund (refund_failure) is money back on the balance, neither the
// refund nor a payment: another movement, for the shop to match.
var stripeCategories = map[string]PayoutKind{
	"charge": PayoutCharge, "refund": PayoutRefund,
	"dispute": PayoutDispute, "dispute_reversal": PayoutDispute,
	"fee": PayoutFee, "network_cost": PayoutFee,
}

// ParsePayouts reads a payout report, recognising its format from the
// content: Stripe's itemized payout reconciliation report or Revolut's
// merchant reconciliation statement.
// Movements not paid out yet (no payout) are left out. Payouts come in the
// order the file first names them, their movements in file order.
func ParsePayouts(data []byte) ([]Payout, Format, error) {
	if len(data) > MaxSize {
		return nil, "", ErrInvalid
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	switch {
	case isStripePayouts(trimmed):
		out, err := parseStripePayouts(trimmed)
		return out, StripePayouts, err
	case isRevolutPayoutStatements(trimmed):
		out, err := parseRevolutPayoutStatements(trimmed)
		return out, RevolutPayoutStatements, err
	case isRevolutPayouts(trimmed):
		out, err := parseRevolutPayouts(trimmed)
		return out, RevolutPayouts, err
	}
	return nil, "", ErrUnknownFormat
}

func parseStripePayouts(data []byte) ([]Payout, error) {
	rows, err := readCSV(data, ',')
	if err != nil || len(rows) == 0 {
		return nil, ErrInvalid
	}
	idx := map[string]int{}
	for i, h := range rows[0] {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	pick := func(names ...string) int {
		for _, n := range names {
			if i, ok := idx[n]; ok {
				return i
			}
		}
		return -1
	}
	cols := struct{ payout, effective, id, created, currency, gross, fee, category, desc, pi, charge, source int }{
		pick("automatic_payout_id"), pick("automatic_payout_effective_at", "automatic_payout_effective_at_utc"),
		pick("balance_transaction_id"), pick("created", "created_utc"), pick("currency"), pick("gross"), pick("fee"),
		pick("reporting_category"), pick("description"), pick("payment_intent_id"), pick("charge_id"), pick("source_id"),
	}
	for _, c := range []int{cols.payout, cols.effective, cols.id, cols.created, cols.currency, cols.gross, cols.fee, cols.category} {
		if c < 0 {
			return nil, fmt.Errorf("%w: a required column is missing", ErrInvalid)
		}
	}
	g := newPayoutGroups()
	for i, row := range rows[1:] {
		n := i + 2
		if blank(row) {
			continue
		}
		cell := func(c int) string {
			if c < 0 || c >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[c])
		}
		payout, category := cell(cols.payout), strings.ToLower(cell(cols.category))
		if payout == "" || category == "payout" {
			continue
		}
		effective, err1 := dateTime(cell(cols.effective))
		created, err2 := dateTime(cell(cols.created))
		gross, err3 := csvCents(cell(cols.gross), false)
		fee, err4 := csvCents(cell(cols.fee), false)
		if err := errors.Join(err1, err2, err3, err4); err != nil || cell(cols.id) == "" {
			return nil, &RowError{n, "unreadable"}
		}
		kind, ok := stripeCategories[category]
		if !ok {
			kind = PayoutOther
		}
		charge := cell(cols.charge)
		if charge == "" && strings.HasPrefix(cell(cols.source), "ch_") {
			charge = cell(cols.source)
		}
		g.add(payout, effective, strings.ToUpper(cell(cols.currency)), PayoutLine{
			ID: cell(cols.id), Kind: kind, Date: created, Gross: gross, Fee: fee, Currency: strings.ToUpper(cell(cols.currency)),
			Description: cell(cols.desc), PaymentRef: cell(cols.pi), ChargeRef: charge,
		})
	}
	return g.list(), nil
}

// dateTime reads the day of a Stripe date or date-time ("2026-11-04",
// "2026-11-04 13:00:00", RFC 3339).
func dateTime(s string) (time.Time, error) {
	if len(s) < 10 {
		return time.Time{}, errors.New("date unreadable")
	}
	return time.Parse(time.DateOnly, s[:10])
}

// ParseMappedPayouts reads a provider's payout report with the shop's
// mapping: Payout names the payout each row is settled in (rows without
// one are not paid out yet and left out), the amount is the movement's
// gross and Fee what the provider kept on it. The Type column, when
// mapped, says what a row is (see mappedKind); otherwise a row with a
// positive gross is a payment, a negative one a refund, and one with only
// a fee a fee.
// A payout's date is its latest row's.
func ParseMappedPayouts(data []byte, m CSVMapping) ([]Payout, error) {
	if m.Payout == nil {
		return nil, ErrInvalidMapping
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, ErrInvalid
	}
	rows, err := readCSV(data, m.Delimiter)
	if err != nil {
		return nil, err
	}
	layout := DateFormats[m.DateFormat]
	g := newPayoutGroups()
	seen := map[string]int{}
	for i, row := range rows {
		n := i + 1
		if i < m.SkipRows || blank(row) {
			continue
		}
		cell := func(c *int) (string, bool) {
			if c == nil {
				return "", true
			}
			if *c >= len(row) {
				return "", false
			}
			return strings.TrimSpace(row[*c]), true
		}
		payout, ok := cell(m.Payout)
		if !ok {
			return nil, &RowError{n, "column missing"}
		}
		if payout == "" {
			continue
		}
		date, ok := cell(&m.Date)
		if !ok {
			return nil, &RowError{n, "column missing"}
		}
		d, err := time.Parse(layout, date)
		if err != nil {
			return nil, &RowError{n, "date unreadable"}
		}
		gross, err := m.amount(cell)
		if err != nil {
			return nil, &RowError{n, err.Error()}
		}
		feeText, ok := cell(m.Fee)
		if !ok {
			return nil, &RowError{n, "column missing"}
		}
		fee, err := csvCents(feeText, m.DecimalComma)
		if err != nil {
			return nil, &RowError{n, err.Error()}
		}
		fee = abs(fee)
		if gross == 0 && fee == 0 {
			continue
		}
		ref, ok1 := cell(m.Reference)
		desc, ok2 := cell(m.Description)
		typ, ok3 := cell(m.Type)
		if !ok1 || !ok2 || !ok3 {
			return nil, &RowError{n, "column missing"}
		}
		kind := mappedKind(typ, gross)
		raw := fmt.Sprintf("%s|%s|%d|%d|%s|%s", payout, d.Format(time.DateOnly), gross, fee, ref, desc)
		seen[raw]++
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", raw, seen[raw])))
		g.add(payout, d, "", PayoutLine{ID: "row-" + hex.EncodeToString(sum[:16]), Kind: kind, Date: d, Gross: gross, Fee: fee,
			Description: desc, PaymentRef: ref})
	}
	return g.list(), nil
}

// mappedKind is what a mapped report's row is, by its type (a provider's
// word for it, e.g. Revolut's PAYMENT, REFUND, CHARGEBACK, FEE), else by
// its gross: positive a payment, negative a refund, none a fee.
func mappedKind(typ string, gross int64) PayoutKind {
	t := strings.ToLower(typ)
	switch {
	case strings.Contains(t, "chargeback"), strings.Contains(t, "dispute"):
		return PayoutDispute
	case strings.Contains(t, "refund") && (strings.Contains(t, "fail") || strings.Contains(t, "revers")):
		return PayoutOther
	case strings.Contains(t, "refund"):
		return PayoutRefund
	case strings.Contains(t, "fee"):
		return PayoutFee
	}
	switch {
	case gross == 0:
		return PayoutFee
	case gross < 0:
		return PayoutRefund
	}
	return PayoutCharge
}

// payoutGroups gathers lines into payouts in the order they first come.
type payoutGroups struct {
	order []string
	by    map[string]*Payout
}

func newPayoutGroups() *payoutGroups { return &payoutGroups{by: map[string]*Payout{}} }

// add puts l in payout id; the payout's date is the latest date given.
func (g *payoutGroups) add(id string, date time.Time, currency string, l PayoutLine) {
	p, ok := g.by[id]
	if !ok {
		p = &Payout{ID: id, Date: date, Currency: currency}
		g.by[id] = p
		g.order = append(g.order, id)
	}
	if date.After(p.Date) {
		p.Date = date
	}
	p.Lines = append(p.Lines, l)
}

func (g *payoutGroups) list() []Payout {
	out := make([]Payout, len(g.order))
	for i, id := range g.order {
		out[i] = *g.by[id]
	}
	return out
}

// PayoutFormat is the format of a payout report ParsePayouts recognises;
// ok false for any other file.
func PayoutFormat(data []byte) (Format, bool) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	switch {
	case isStripePayouts(trimmed):
		return StripePayouts, true
	case isRevolutPayoutStatements(trimmed):
		return RevolutPayoutStatements, true
	case isRevolutPayouts(trimmed):
		return RevolutPayouts, true
	}
	return "", false
}

// IsPayoutReport says whether data is a payout report ParsePayouts
// recognises.
func IsPayoutReport(data []byte) bool {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	return isStripePayouts(trimmed) || isRevolutPayoutStatements(trimmed) || isRevolutPayouts(trimmed)
}
