package bankfile

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// RevolutPayouts is Revolut Business's merchant reconciliation statement
// (#329): one row per settlement, refund and transfer of the merchant
// account, with the balance after each. Its rows name no payout: a payout
// is a Transfer out of the merchant balance ("Merchant payout to an
// internal account"), and it pays out every movement since the previous
// one.
const RevolutPayouts Format = "revolut_payouts"

// isRevolutPayouts recognises the statement by its header.
func isRevolutPayouts(data []byte) bool {
	first, _, _ := bytes.Cut(data, []byte("\n"))
	for _, h := range []string{"Settlement amount", "Processing fee", "Balance", "Transaction ID", "Date & Time Completed (UTC)"} {
		if !bytes.Contains(first, []byte(h)) {
			return false
		}
	}
	return true
}

// revolutKinds maps the statement's types onto payout kinds; the rest are
// other movements. Transfers are the payouts themselves.
var revolutKinds = map[string]PayoutKind{
	"settlement": PayoutCharge, "refund": PayoutRefund, "chargeback": PayoutDispute,
	"chargeback reversal": PayoutDispute, "dispute": PayoutDispute, "fee": PayoutFee,
}

// revolutRow is a completed row of the statement.
type revolutRow struct {
	at                    time.Time
	n                     int
	typ, id, desc, ccy    string
	settled, fee, balance int64
	order, related        string
}

// parseRevolutPayouts groups the statement's movements into the payouts
// that paid them out, oldest first. A payout is complete when the balance
// was zero before its first movement and its movements add up to it; the
// first payout of a statement starting in the middle of one is not, and
// is returned Incomplete. Movements after the last payout are not paid
// out yet and are left out.
func parseRevolutPayouts(data []byte) ([]Payout, error) {
	rows, err := readCSV(data, ',')
	if err != nil || len(rows) == 0 {
		return nil, ErrInvalid
	}
	idx := map[string]int{}
	for i, h := range rows[0] {
		idx[strings.TrimSpace(h)] = i
	}
	col := func(name string) int {
		if i, ok := idx[name]; ok {
			return i
		}
		return -1
	}
	c := struct{ completed, state, typ, desc, ccy, settled, fx, fee, balance, id, related, order int }{
		col("Date & Time Completed (UTC)"), col("State"), col("Type"), col("Description"), col("Settlement currency"),
		col("Settlement amount"), col("FX fee"), col("Processing fee"), col("Balance"), col("Transaction ID"),
		col("Related transaction ID"), col("Order ID"),
	}
	for _, i := range []int{c.completed, c.state, c.typ, c.settled, c.fee, c.balance, c.id} {
		if i < 0 {
			return nil, fmt.Errorf("%w: a required column is missing", ErrInvalid)
		}
	}
	var list []revolutRow
	for i, row := range rows[1:] {
		n := i + 2
		if blank(row) {
			continue
		}
		cell := func(i int) string {
			if i < 0 || i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		if !strings.EqualFold(cell(c.state), "COMPLETED") {
			continue // pending, declined or reverted: not on the balance
		}
		at, err1 := revolutTime(cell(c.completed))
		settled, err2 := csvCents(cell(c.settled), false)
		fee, err3 := csvCents(cell(c.fee), false)
		fx, err4 := csvCents(cell(c.fx), false)
		balance, err5 := csvCents(cell(c.balance), false)
		if err := errors.Join(err1, err2, err3, err4, err5); err != nil || cell(c.id) == "" {
			return nil, &RowError{n, "unreadable"}
		}
		list = append(list, revolutRow{at: at, n: n, typ: strings.ToLower(cell(c.typ)), id: cell(c.id), desc: cell(c.desc),
			ccy: strings.ToUpper(cell(c.ccy)), settled: settled, fee: -(fee + fx), balance: balance,
			order: cell(c.order), related: cell(c.related)})
	}
	// Revolut lists the newest first; the payouts are read oldest first.
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].at.Equal(list[j].at) {
			return list[i].at.Before(list[j].at)
		}
		return list[i].n > list[j].n
	})
	var out []Payout
	var lines []PayoutLine
	var before, net int64 // the balance before the first movement; what the movements add
	for _, r := range list {
		if r.typ == "transfer" && r.settled < 0 {
			if len(lines) > 0 {
				out = append(out, Payout{ID: r.id, Date: r.at, Currency: r.ccy, Lines: lines,
					Incomplete: before != 0 || net != -r.settled})
			}
			lines, net = nil, 0
			continue
		}
		if len(lines) == 0 {
			before = r.balance - r.settled
		}
		kind, ok := revolutKinds[r.typ]
		if !ok {
			kind = PayoutOther
		}
		lines = append(lines, PayoutLine{ID: r.id, Kind: kind, Date: r.at, Gross: r.settled + r.fee, Fee: r.fee, Currency: r.ccy,
			Description: r.desc, PaymentRef: r.order, ChargeRef: chargeRef(kind, r)})
		net += r.settled
	}
	return out, nil
}

// chargeRef is the payment a movement is about: the sale's own
// transaction, or for a refund the transaction it refunds.
func chargeRef(kind PayoutKind, r revolutRow) string {
	if kind != PayoutCharge && r.related != "" {
		return r.related
	}
	return r.id
}

// revolutTime reads "2026-12-28 22:27:01.891978" (UTC).
func revolutTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, errors.New("date unreadable")
}
