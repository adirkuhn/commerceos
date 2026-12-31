package bankfile

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"
)

// RevolutPayoutStatements is the Revolut Merchant API's payout statement
// report (payout_statement_report) of one or more payouts, as the Revolut
// payout sync merges them (#412): each row led by payout_id, the payout it
// is a statement of. Unlike the merchant reconciliation statement
// (RevolutPayouts) every payout is whole: its rows are all the movements
// it pays out, and payout_total_amount is what it paid.
const RevolutPayoutStatements Format = "revolut_payout_statements"

// isRevolutPayoutStatements recognises the merged statement by its header.
func isRevolutPayoutStatements(data []byte) bool {
	first, _, _ := bytes.Cut(data, []byte("\n"))
	return bytes.HasPrefix(first, []byte("payout_id,")) && bytes.Contains(first, []byte("affected_payout_amount")) &&
		bytes.Contains(first, []byte("settlement_amount"))
}

// revolutStatementKind maps the statement's row types onto payout kinds;
// the rest (top-ups, transfers, reserve blocks, balance holds) are other
// movements.
func revolutStatementKind(typ string) PayoutKind {
	switch {
	case typ == "Settlement":
		return PayoutCharge
	case typ == "Refund":
		return PayoutRefund
	case strings.HasPrefix(typ, "Customer dispute"):
		return PayoutDispute
	case typ == "IC++ post-billing fee", typ == "Fee refund":
		return PayoutFee
	}
	return PayoutOther
}

// isRevolutPayoutRow: the row of the transfer that is the payout itself.
func isRevolutPayoutRow(typ string) bool {
	return typ == "Payout" || typ == "Payout with FX" || typ == "Payout to an external account"
}

type revolutStatement struct {
	payout     Payout
	transferID string
	total      int64
	net        int64
}

// parseRevolutPayoutStatements groups the rows by payout. A row that did
// not count towards the payout (affected_payout_amount false) is left out.
// A payout is named after its own transfer's ledger id, the id the
// uploaded merchant statement gives it, so the two never add it twice;
// without that row it keeps Revolut's payout id. A payout whose movements
// do not add up to its total is returned Incomplete, never booked.
func parseRevolutPayoutStatements(data []byte) ([]Payout, error) {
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
	c := struct{ payout, affected, id, order, typ, completed, fee, settled, ccy, total, date, origTx, origOrder int }{
		col("payout_id"), col("affected_payout_amount"), col("transaction_id"), col("order_id"), col("type"),
		col("completed_date"), col("fee_amount"), col("settlement_amount"), col("settlement_currency"),
		col("payout_total_amount"), col("payout_date"), col("original_transaction_id"), col("original_order_id"),
	}
	for _, i := range []int{c.payout, c.affected, c.id, c.typ, c.settled, c.ccy, c.total, c.date} {
		if i < 0 {
			return nil, fmt.Errorf("%w: a required column is missing", ErrInvalid)
		}
	}
	by := map[string]*revolutStatement{}
	var order []string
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
		id := cell(c.payout)
		if id == "" || !strings.EqualFold(cell(c.affected), "true") {
			continue
		}
		s, ok := by[id]
		if !ok {
			day, err1 := revolutDay(cell(c.date))
			total, err2 := csvCents(cell(c.total), false)
			if err := errors.Join(err1, err2); err != nil {
				return nil, &RowError{n, "unreadable"}
			}
			s = &revolutStatement{payout: Payout{ID: id, Date: day, Currency: strings.ToUpper(cell(c.ccy))}, total: total}
			by[id] = s
			order = append(order, id)
		}
		typ := cell(c.typ)
		settled, err1 := csvCents(cell(c.settled), false)
		fee, err2 := csvCents(cell(c.fee), false)
		if err := errors.Join(err1, err2); err != nil {
			return nil, &RowError{n, "unreadable"}
		}
		if isRevolutPayoutRow(typ) {
			s.transferID = cell(c.id)
			continue
		}
		at, err := revolutTime(cell(c.completed))
		if err != nil {
			at = s.payout.Date
		}
		if fee < 0 {
			fee = -fee
		}
		kind := revolutStatementKind(typ)
		payment, charge := cell(c.order), cell(c.id)
		if kind != PayoutCharge {
			if o := cell(c.origOrder); o != "" {
				payment = o
			}
			if tx := cell(c.origTx); tx != "" {
				charge = tx
			}
		}
		s.payout.Lines = append(s.payout.Lines, PayoutLine{ID: cell(c.id), Kind: kind, Date: at, Gross: settled + fee, Fee: fee,
			Currency: strings.ToUpper(cell(c.ccy)), Description: typ, PaymentRef: payment, ChargeRef: charge})
		s.net += settled
	}
	out := make([]Payout, 0, len(order))
	for _, id := range order {
		s := by[id]
		if s.transferID != "" {
			s.payout.ID = s.transferID
		}
		s.payout.Incomplete = s.net != s.total
		out = append(out, s.payout)
	}
	return out, nil
}

// revolutDay reads the day of a Merchant API timestamp (RFC 3339 in UTC,
// as the report's default ETC/UTC timezone writes it).
func revolutDay(s string) (time.Time, error) {
	t, err := revolutTime(s)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
}
