package banking

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// PeriodLocks tells which days are locked: a closed year, a filed VAT
// return, or before the books start.
type PeriodLocks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

// WithPayoutBooking lets a payout report's reading also book its payouts
// (see bookPayouts); without it payouts are only kept.
func (s *Service) WithPayoutBooking(r banking.PayoutBookingRepository, locks PeriodLocks) *Service {
	s.payoutBooking, s.locks = r, locks
	return s
}

// BooksPayouts says whether the service books payouts: reading a report
// books them, and a bank row that arrives is matched to its payout.
func (s *Service) BooksPayouts() bool { return s.payoutBooking != nil && s.locks != nil }

// PayoutBooking is what booking a reading's payouts did.
type PayoutBooking struct {
	// FeesBooked counts payouts whose fees were booked now, RowsMatched
	// those whose net was matched to a bank row now, RowsAdopted those
	// whose bank row was already matched to the provider by hand.
	FeesBooked, RowsMatched, RowsAdopted int
	// LinesLinked counts movements linked to the shop's payments now;
	// Unlinked the payments and refunds that are still not (the shop's
	// payment is not booked on the provider account, or not found).
	LinesLinked, Unlinked int
	// RowsAdded counts the rows made for chargebacks and other movements
	// no payment books.
	RowsAdded int
	// Locked are the provider ids of payouts dated in a locked period:
	// kept, not booked.
	Locked []string
}

// payoutPlan is one payout's booking as worked out before it is written.
type payoutPlan struct {
	p *banking.ProviderPayout
	// known: the payout was stored by an earlier reading; bankBefore,
	// feeBefore and linkedBefore are what it had then.
	known                 bool
	bankBefore, feeBefore *string
	linkedBefore          []lineLink
	locked                bool
	// bankRow is the bank row picked for the net; adopted when it was
	// matched to the provider by hand already.
	bankRow *banking.PayoutRowCandidate
	feeRow  *string // an adopted fee row (BookPayout's)
	feeKey  string  // the fee row to add, by key
	lineKey map[int]string
	pays    map[int]string
}

// planPayouts works out what is not booked yet of the given payouts of
// provider account a (fresh ones not stored yet, known ones as stored):
// the payments to link, the bank row of each net, and the rows to add to
// the provider account (returned, for the reading to store).
func (s *Service) planPayouts(ctx context.Context, a banking.Account, ps []*banking.ProviderPayout, now time.Time) (
	[]payoutPlan, []banking.Transaction, *PayoutBooking, error) {
	res := &PayoutBooking{}
	lock, err := s.locks.Lock(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	plans := make([]payoutPlan, len(ps))
	var first, last time.Time
	for i, p := range ps {
		plans[i] = payoutPlan{p: p, known: p.ID != "", bankBefore: p.BankTransactionID, feeBefore: p.FeeTransactionID,
			locked: lock.Locked(p.PaidOn), lineKey: map[int]string{}}
		for _, l := range p.Lines {
			plans[i].linkedBefore = append(plans[i].linkedBefore, linkOf(l))
		}
		for _, l := range p.Lines {
			if first.IsZero() || l.OccurredOn.Before(first) {
				first = l.OccurredOn
			}
			if l.OccurredOn.After(last) {
				last = l.OccurredOn
			}
		}
		if plans[i].locked {
			res.Locked = append(res.Locked, p.ExternalID)
		}
	}

	// Payments: one read for every line of the reading.
	if a.LedgerAccountID != nil && !first.IsZero() {
		cands, err := s.payoutBooking.PaymentCandidates(ctx, *a.LedgerAccountID,
			first.AddDate(0, 0, -banking.PaymentDays), last.AddDate(0, 0, banking.PaymentDays))
		if err != nil {
			return nil, nil, nil, err
		}
		for i := range plans {
			plans[i].pays = banking.LinkPayments(plans[i].p.Lines, cands)
			// A payment is linked once over the whole reading.
			taken := map[string]bool{}
			for _, id := range plans[i].pays {
				taken[id] = true
			}
			kept := cands[:0]
			for _, c := range cands {
				if !taken[c.ID] {
					kept = append(kept, c)
				}
			}
			cands = kept
		}
	}

	// Bank rows for the nets: one read for every payout.
	var amounts []int64
	var from, to time.Time
	for _, pl := range plans {
		if pl.locked || pl.p.BankTransactionID != nil {
			continue
		}
		net := pl.p.Totals().NetMinor
		if net <= 0 {
			continue
		}
		amounts = append(amounts, net)
		f, t := pl.p.PaidOn.AddDate(0, 0, -banking.PayoutDaysBefore), pl.p.PaidOn.AddDate(0, 0, banking.PayoutDaysAfter)
		if from.IsZero() || f.Before(from) {
			from = f
		}
		if t.After(to) {
			to = t
		}
	}
	if len(amounts) > 0 {
		rows, err := s.payoutBooking.PayoutRowCandidates(ctx, a.ID, amounts, from, to)
		if err != nil {
			return nil, nil, nil, err
		}
		// The provider's stored payouts still without a bank row that
		// could take one of these rows too: a row that fits two payouts
		// is left alone (never guess).
		others, err := s.payoutBooking.UnmatchedPayouts(ctx, amounts,
			from.AddDate(0, 0, -banking.PayoutDaysAfter), to.AddDate(0, 0, banking.PayoutDaysBefore))
		if err != nil {
			return nil, nil, nil, err
		}
		all := make([]banking.ProviderPayout, 0, len(plans)+len(others))
		inReading := map[string]bool{}
		for _, pl := range plans {
			all = append(all, *pl.p)
			if pl.p.ID != "" {
				inReading[pl.p.ID] = true
			}
		}
		for _, o := range others {
			if o.AccountID == a.ID && !inReading[o.ID] {
				all = append(all, o)
			}
		}
		pairs := banking.PairPayoutRows(all, map[string][]banking.PayoutRowCandidate{a.ID: rows})
		for i := range plans {
			pl := &plans[i]
			c, ok := pairs[i]
			if !ok || pl.locked || (!c.AllocatedToProvider && lock.Locked(c.BookingDate)) {
				continue
			}
			pl.bankRow = &c
		}
	}

	// Rows on the provider account: the fees, and the movements no
	// payment books.
	var add []banking.Transaction
	for i := range plans {
		pl := &plans[i]
		if pl.locked {
			continue
		}
		if fees := pl.p.Totals().FeesMinor; fees > 0 && pl.p.FeeTransactionID == nil {
			if pl.bankRow != nil && pl.bankRow.AllocatedToProvider {
				fee, err := s.match.PayoutFee(ctx, pl.bankRow.ID)
				if err != nil {
					return nil, nil, nil, err
				}
				if fee != nil {
					pl.feeRow = &fee.ID
				}
			}
			if pl.feeRow == nil {
				r := banking.FeeRow(a, *pl.p, fees, now)
				pl.feeKey = r.DedupeKey
				add = append(add, r)
			}
		}
		for j, l := range pl.p.Lines {
			if l.TransactionID != nil || !banking.NeedsRow(l) || lock.Locked(l.OccurredOn) {
				continue
			}
			r := banking.LineRow(a, *pl.p, l, now)
			pl.lineKey[j] = r.DedupeKey
			add = append(add, r)
		}
	}
	return plans, add, res, nil
}

// linkPlans puts what was planned on the payouts: the rows added (found
// by key once stored), the bank row, the payments.
func (s *Service) linkPlans(ctx context.Context, a banking.Account, plans []payoutPlan, res *PayoutBooking) error {
	var keys []string
	for _, pl := range plans {
		if pl.feeKey != "" {
			keys = append(keys, pl.feeKey)
		}
		for _, k := range pl.lineKey {
			keys = append(keys, k)
		}
	}
	ids := map[string]string{}
	if len(keys) > 0 {
		var err error
		if ids, err = s.payoutBooking.RowsByKeys(ctx, a.ID, keys); err != nil {
			return err
		}
	}
	for i := range plans {
		pl := &plans[i]
		if id, ok := ids[pl.feeKey]; ok && pl.feeKey != "" {
			pl.p.FeeTransactionID = &id
		} else if pl.feeRow != nil {
			pl.p.FeeTransactionID = pl.feeRow
		}
		if pl.bankRow != nil {
			id := pl.bankRow.ID
			pl.p.BankTransactionID = &id
		}
		for j := range pl.p.Lines {
			l := &pl.p.Lines[j]
			if id, ok := pl.pays[j]; ok {
				l.InvoicePaymentID = &id
				res.LinesLinked++
			}
			if k, ok := pl.lineKey[j]; ok {
				if id, ok := ids[k]; ok {
					l.TransactionID = &id
				}
			}
			if (l.Kind == bankfile.PayoutCharge || l.Kind == bankfile.PayoutRefund) && l.InvoicePaymentID == nil {
				res.Unlinked++
			}
		}
	}
	return nil
}

// finishPlans writes what linkPlans put on known payouts, books the rows
// added now (fees on the payment fees account) and the bank rows matched
// now (a transfer from the provider account), and records each payout's
// booking. added are the rows the reading added.
func (s *Service) finishPlans(ctx context.Context, a banking.Account, plans []payoutPlan, added []banking.Transaction, res *PayoutBooking) error {
	fresh := map[string]banking.Transaction{}
	for _, t := range added {
		fresh[t.ID] = t
	}
	feeAccount := ""
	for i := range plans {
		pl := &plans[i]
		p := pl.p
		if pl.known {
			var links []banking.LineLink
			for j, l := range p.Lines {
				if pl.linkedBefore[j] != linkOf(l) {
					links = append(links, banking.LineLink{LineID: l.ID, InvoicePaymentID: l.InvoicePaymentID, TransactionID: l.TransactionID})
				}
			}
			if err := s.payoutBooking.LinkLines(ctx, links); err != nil {
				return err
			}
			if !sameID(pl.bankBefore, p.BankTransactionID) || !sameID(pl.feeBefore, p.FeeTransactionID) {
				if err := s.payoutBooking.SetPayoutRows(ctx, p.ID, p.BankTransactionID, p.FeeTransactionID); err != nil {
					return err
				}
			}
		}
		if p.FeeTransactionID != nil && !sameID(pl.feeBefore, p.FeeTransactionID) {
			if t, ok := fresh[*p.FeeTransactionID]; ok {
				if feeAccount == "" {
					id, err := s.match.PaymentFeesAccount(ctx)
					if err != nil {
						return err
					}
					if id == "" {
						return banking.ErrPayoutFeeAccount
					}
					feeAccount = id
				}
				if err := s.allocate(ctx, t, banking.AllocationInput{AmountMinor: t.AmountMinor, LedgerAccountID: &feeAccount}, banking.ViaManual, nil); err != nil {
					return err
				}
				res.FeesBooked++
			}
		}
		for _, l := range p.Lines {
			if l.TransactionID != nil {
				if _, ok := fresh[*l.TransactionID]; ok {
					res.RowsAdded++
				}
			}
		}
		if pl.bankRow != nil {
			if pl.bankRow.AllocatedToProvider {
				res.RowsAdopted++
			} else {
				t, err := s.match.LockTransaction(ctx, pl.bankRow.ID)
				if err != nil {
					return err
				}
				if err := s.allocate(ctx, *t, banking.AllocationInput{AmountMinor: t.AmountMinor, CounterAccountID: &a.ID}, banking.ViaManual, nil); err != nil {
					return err
				}
				res.RowsMatched++
			}
		}
		if err := s.recordBooking(ctx, *pl); err != nil {
			return err
		}
	}
	return nil
}

// lineLink is what a line is linked to, to compare before and after.
type lineLink struct{ payment, row string }

func linkOf(l banking.PayoutLine) lineLink {
	var out lineLink
	if l.InvoicePaymentID != nil {
		out.payment = *l.InvoicePaymentID
	}
	if l.TransactionID != nil {
		out.row = *l.TransactionID
	}
	return out
}

func sameID(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// recordBooking raises the payout's booking event when something of it
// changed: its bank row, its fee row, the lines linked.
func (s *Service) recordBooking(ctx context.Context, pl payoutPlan) error {
	p := pl.p
	linked, rows, linkedBefore, rowsBefore := 0, 0, 0, 0
	for j, l := range p.Lines {
		after, before := linkOf(l), pl.linkedBefore[j]
		if after.payment != "" {
			linked++
		}
		if after.row != "" {
			rows++
		}
		if before.payment != "" {
			linkedBefore++
		}
		if before.row != "" {
			rowsBefore++
		}
	}
	ch := eventrecord.NewChanges().
		Set("bank_transaction_id", pl.bankBefore, p.BankTransactionID).
		Set("fee_transaction_id", pl.feeBefore, p.FeeTransactionID).
		Set("lines_linked", linkedBefore, linked).
		Set("lines_with_row", rowsBefore, rows)
	if len(ch.Fields()) == 0 {
		return nil
	}
	data := eventrecord.Data{"account_id": p.AccountID, "adopted": pl.bankRow != nil && pl.bankRow.AllocatedToProvider}
	return eventrecord.Record(ctx, s.outbox, events.BankProviderPayoutBooked, p.ID, data, ch)
}
