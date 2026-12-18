package banking

import (
	"context"
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// matchArrivedPayouts matches bank rows that just arrived on bank account
// a (a statement file, a mapped CSV, a feed, a row typed by hand) to the
// provider payouts that are stored but have no bank row yet: the payout
// report came first. A row is matched only when it is sure (see
// banking.PairArrivedRows) and neither the payout nor the row is in a
// locked period; it is then booked as on a payout report's reading
// (finishPlans). It returns the ids of the rows matched.
func (s *Service) matchArrivedPayouts(ctx context.Context, a banking.Account, added []banking.Transaction) (map[string]bool, error) {
	if s.payoutBooking == nil || s.locks == nil || a.Kind != banking.KindBank {
		return nil, nil
	}
	arrived := map[string]bool{}
	var amounts []int64
	var first, last time.Time
	for _, t := range added {
		if t.AmountMinor <= 0 || t.LinkedMinor != 0 {
			continue
		}
		arrived[t.ID] = true
		amounts = append(amounts, t.AmountMinor)
		if first.IsZero() || t.BookingDate.Before(first) {
			first = t.BookingDate
		}
		if t.BookingDate.After(last) {
			last = t.BookingDate
		}
	}
	if len(amounts) == 0 {
		return nil, nil
	}
	// A row arrives at most PayoutDaysAfter days after its payout and
	// PayoutDaysBefore before it.
	payouts, err := s.payoutBooking.UnmatchedPayouts(ctx, amounts,
		first.AddDate(0, 0, -banking.PayoutDaysAfter), last.AddDate(0, 0, banking.PayoutDaysBefore))
	if err != nil || len(payouts) == 0 {
		return nil, err
	}
	sort.SliceStable(payouts, func(i, j int) bool {
		if !payouts[i].PaidOn.Equal(payouts[j].PaidOn) {
			return payouts[i].PaidOn.Before(payouts[j].PaidOn)
		}
		return payouts[i].ID < payouts[j].ID
	})

	// Every row that could have received them, per provider account (a
	// row matched by hand is so to one provider): an older row that fits
	// as well makes the arrived one unsure.
	type span struct {
		amounts  []int64
		from, to time.Time
	}
	spans := map[string]*span{}
	var providers []string
	for _, p := range payouts {
		sp := spans[p.AccountID]
		if sp == nil {
			sp = &span{}
			spans[p.AccountID] = sp
			providers = append(providers, p.AccountID)
		}
		sp.amounts = append(sp.amounts, p.Totals().NetMinor)
		f, t := p.PaidOn.AddDate(0, 0, -banking.PayoutDaysBefore), p.PaidOn.AddDate(0, 0, banking.PayoutDaysAfter)
		if sp.from.IsZero() || f.Before(sp.from) {
			sp.from = f
		}
		if t.After(sp.to) {
			sp.to = t
		}
	}
	rows := map[string][]banking.PayoutRowCandidate{}
	for _, id := range providers {
		sp := spans[id]
		if rows[id], err = s.payoutBooking.PayoutRowCandidates(ctx, id, sp.amounts, sp.from, sp.to); err != nil {
			return nil, err
		}
	}
	pairs := banking.PairArrivedRows(payouts, rows, arrived)
	if len(pairs) == 0 {
		return nil, nil
	}

	lock, err := s.locks.Lock(ctx)
	if err != nil {
		return nil, err
	}
	plans := map[string][]payoutPlan{}
	for i := range payouts {
		c, ok := pairs[i]
		p := &payouts[i]
		if !ok || lock.Locked(p.PaidOn) || lock.Locked(c.BookingDate) {
			continue
		}
		pl := payoutPlan{p: p, known: true, bankBefore: p.BankTransactionID, feeBefore: p.FeeTransactionID, lineKey: map[int]string{}, bankRow: &c}
		for _, l := range p.Lines {
			pl.linkedBefore = append(pl.linkedBefore, linkOf(l))
		}
		plans[p.AccountID] = append(plans[p.AccountID], pl)
	}
	matched := map[string]bool{}
	for _, id := range providers {
		if len(plans[id]) == 0 {
			continue
		}
		provider, err := s.repo.GetAccount(ctx, id)
		if err != nil {
			return nil, err
		}
		res := &PayoutBooking{}
		if err := s.linkPlans(ctx, provider.Account, plans[id], res); err != nil {
			return nil, err
		}
		if err := s.finishPlans(ctx, provider.Account, plans[id], nil, res); err != nil {
			return nil, err
		}
		for _, pl := range plans[id] {
			matched[pl.bankRow.ID] = true
		}
	}
	return matched, nil
}
