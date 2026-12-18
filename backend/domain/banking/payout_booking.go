package banking

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfile"
)

// Booking a provider payout: its payments are linked to the shop's own
// payments booked on the provider's ledger account, the fees it kept are
// booked on the payment fees account as a row on the provider account, a
// chargeback (which no payment books) becomes a row on the provider
// account to match like any statement row, and the net payout is matched
// to the bank row that received it as a transfer from the provider
// account. What is already there is adopted, never booked twice.

// PaymentDays is how far a payment's date may be from its movement's
// in the payout report for the two to be matched by amount alone.
const PaymentDays = 3

// Payout arrival: the bank row of a payout is booked at most
// PayoutDaysBefore days before the day the payout left the provider and
// at most PayoutDaysAfter days after.
const (
	PayoutDaysBefore = 2
	PayoutDaysAfter  = 7
)

// PaymentCandidate is a payment of a sales invoice booked on the
// provider's ledger account that no payout line is linked to yet, with
// the provider ids its order carries (Refs).
type PaymentCandidate struct {
	ID          string
	PaidOn      time.Time
	AmountMinor int64
	Refs        []string
}

// linksPayments says whether a movement of kind settles a shop's payment:
// a payment, or a refund (a payment back).
func linksPayments(k bankfile.PayoutKind) bool {
	return k == bankfile.PayoutCharge || k == bankfile.PayoutRefund
}

// LinkPayments pairs the payout lines not linked yet with the shop's
// payments, each at most once: by the provider's payment id where the
// line and the payment's order both have one (same amount), else by
// amount and date (at most PaymentDays apart, closest first). It returns
// the payment id per line index.
func LinkPayments(lines []PayoutLine, cands []PaymentCandidate) map[int]string {
	out := map[int]string{}
	used := map[string]bool{}
	// By reference first, all of them, so an amount-and-date match never
	// takes a payment its reference names.
	for i, l := range lines {
		if !linksPayments(l.Kind) || l.InvoicePaymentID != nil || (l.PaymentRef == "" && l.ChargeRef == "") {
			continue
		}
		for _, c := range cands {
			if used[c.ID] || c.AmountMinor != l.GrossMinor || !hasRef(c.Refs, l.PaymentRef, l.ChargeRef) {
				continue
			}
			out[i], used[c.ID] = c.ID, true
			break
		}
	}
	type pair struct{ line, cand, days int }
	var pairs []pair
	for i, l := range lines {
		if _, done := out[i]; done || !linksPayments(l.Kind) || l.InvoicePaymentID != nil {
			continue
		}
		for j, c := range cands {
			if used[c.ID] || c.AmountMinor != l.GrossMinor {
				continue
			}
			if d := daysApart(l.OccurredOn, c.PaidOn); d <= PaymentDays {
				pairs = append(pairs, pair{i, j, d})
			}
		}
	}
	sort.SliceStable(pairs, func(a, b int) bool {
		if pairs[a].days != pairs[b].days {
			return pairs[a].days < pairs[b].days
		}
		if pairs[a].line != pairs[b].line {
			return pairs[a].line < pairs[b].line
		}
		return pairs[a].cand < pairs[b].cand
	})
	for _, p := range pairs {
		id := cands[p.cand].ID
		if _, done := out[p.line]; done || used[id] {
			continue
		}
		out[p.line], used[id] = id, true
	}
	return out
}

func hasRef(refs []string, want ...string) bool {
	for _, w := range want {
		if w == "" {
			continue
		}
		for _, r := range refs {
			if strings.EqualFold(r, w) {
				return true
			}
		}
	}
	return false
}

func daysApart(a, b time.Time) int {
	d := int(dateOf(a).Sub(dateOf(b)).Hours() / 24)
	if d < 0 {
		return -d
	}
	return d
}

// NeedsRow says whether a payout line becomes a row on the provider
// account: a chargeback or another movement no payment of the shop books.
// Payments and refunds are only linked to the shop's own payments (a
// payment not booked yet is listed for the shop to see to, not booked
// here, so it is never booked twice); fees are booked per payout.
func NeedsRow(l PayoutLine) bool {
	return (l.Kind == bankfile.PayoutDispute || l.Kind == bankfile.PayoutOther) && l.GrossMinor != 0
}

// LineRow is the row on the provider account for a payout line that
// needs one (NeedsRow): its gross, on its day, keyed by the payout and
// the line so a later reading finds it again.
func LineRow(a Account, p ProviderPayout, l PayoutLine, now time.Time) Transaction {
	return Transaction{TenantID: a.TenantID, AccountID: a.ID, BookingDate: dateOf(l.OccurredOn), AmountMinor: l.GrossMinor,
		CounterpartyName: a.Name, Description: clip(l.Description), BankReference: clipTo(l.ExternalID, maxText), Source: SourceFile,
		DedupeKey: payoutKey(p, "line|"+l.ExternalID), CreatedAt: now, UpdatedAt: now}
}

// FeeRow is the row on the provider account that books the fees a payout
// kept: fees taken off the balance on the payout's day.
func FeeRow(a Account, p ProviderPayout, fees int64, now time.Time) Transaction {
	return Transaction{TenantID: a.TenantID, AccountID: a.ID, BookingDate: dateOf(p.PaidOn), AmountMinor: -fees,
		CounterpartyName: a.Name, Description: clip("Fees payout " + p.ExternalID), BankReference: clipTo(p.ExternalID, maxText),
		Source: SourceFile, DedupeKey: payoutKey(p, "fees"), CreatedAt: now, UpdatedAt: now}
}

func payoutKey(p ProviderPayout, part string) string {
	return fmt.Sprintf("payout|%s|%s", p.ExternalID, part)
}

// PayoutRowCandidate is a bank row that could have received a payout:
// on another account of the shop, with the payout's net amount.
// AllocatedToProvider says the row is already matched, whole, as a
// transfer from the provider account (by hand); Claimed that another
// payout has it.
type PayoutRowCandidate struct {
	Transaction
	AllocatedToProvider bool
	Claimed             bool
}

// FindPayoutRow picks the bank row that received a payout of net paid
// out on paidOn: unclaimed, not used by another payout of this reading,
// booked within the payout's arrival days, and either unmatched or
// already matched whole as a transfer from the provider (then adopted).
// Of several, the one matched by hand wins, then the closest day after
// the payout, then the earliest stored.
func FindPayoutRow(net int64, paidOn time.Time, cands []PayoutRowCandidate, used map[string]bool) *PayoutRowCandidate {
	if net <= 0 {
		return nil
	}
	var best *PayoutRowCandidate
	better := func(c, b PayoutRowCandidate) bool {
		if c.AllocatedToProvider != b.AllocatedToProvider {
			return c.AllocatedToProvider
		}
		dc, db := daysApart(c.BookingDate, paidOn), daysApart(b.BookingDate, paidOn)
		if dc != db {
			return dc < db
		}
		if !c.CreatedAt.Equal(b.CreatedAt) {
			return c.CreatedAt.Before(b.CreatedAt)
		}
		return c.ID < b.ID
	}
	for i := range cands {
		c := cands[i]
		if used[c.ID] || !fitsPayout(paidOn, net, c) {
			continue
		}
		if best == nil || better(c, *best) {
			best = &cands[i]
		}
	}
	return best
}

// fitsPayout says whether bank row c could have received a payout of net
// paid out on paidOn: not another payout's, the net, booked within the
// payout's arrival days, and unmatched or matched whole to the provider
// by hand.
func fitsPayout(paidOn time.Time, net int64, c PayoutRowCandidate) bool {
	from, to := dateOf(paidOn).AddDate(0, 0, -PayoutDaysBefore), dateOf(paidOn).AddDate(0, 0, PayoutDaysAfter)
	return !c.Claimed && c.AmountMinor == net && !c.BookingDate.Before(from) && !c.BookingDate.After(to) &&
		(c.AllocatedToProvider || c.LinkedMinor == 0)
}

// PairArrivedRows pairs bank rows that just arrived (arrived, by id) with
// payouts that have no bank row yet: the same rule as FindPayoutRow, but
// a payout only gets a row when it is sure. That is when the arrived
// row is the only row that fits the payout and the payout the only one
// the row fits; otherwise both are left for the shop. rows are the
// candidate rows per provider account (AllocatedToProvider is relative to
// it). It returns the row per payout index.
func PairArrivedRows(payouts []ProviderPayout, rows map[string][]PayoutRowCandidate, arrived map[string]bool) map[int]PayoutRowCandidate {
	fits := map[int][]PayoutRowCandidate{}
	perRow := map[string]int{}
	for i, p := range payouts {
		net := p.Totals().NetMinor
		if p.BankTransactionID != nil || net <= 0 {
			continue
		}
		for _, c := range rows[p.AccountID] {
			if fitsPayout(p.PaidOn, net, c) {
				fits[i] = append(fits[i], c)
				perRow[c.ID]++
			}
		}
	}
	out := map[int]PayoutRowCandidate{}
	for i, cs := range fits {
		if c := cs[0]; len(cs) == 1 && arrived[c.ID] && !c.AllocatedToProvider && perRow[c.ID] == 1 {
			out[i] = c
		}
	}
	return out
}

// PayoutBookingRepository is what booking payouts reads and writes beyond
// the payouts themselves. Every call runs in the caller's tenant
// transaction.
type PayoutBookingRepository interface {
	// PaymentCandidates are the sales invoice payments booked on
	// ledgerAccountID, paid from..to, that no payout line is linked to,
	// with the provider ids of their orders.
	PaymentCandidates(ctx context.Context, ledgerAccountID string, from, to time.Time) ([]PaymentCandidate, error)
	// PayoutRowCandidates are the rows on the shop's accounts other than
	// providerAccountID, booked from..to, with one of amounts.
	PayoutRowCandidates(ctx context.Context, providerAccountID string, amounts []int64, from, to time.Time) ([]PayoutRowCandidate, error)
	// UnmatchedPayouts are the payouts, with their lines, of every
	// provider account that have no bank row yet, paid out from..to,
	// whose net is one of amounts.
	UnmatchedPayouts(ctx context.Context, amounts []int64, from, to time.Time) ([]ProviderPayout, error)
	// LinkLines sets the lines' payment and row links (nil leaves one as
	// it is).
	LinkLines(ctx context.Context, links []LineLink) error
	// SetPayoutRows sets a payout's bank row and fee row.
	SetPayoutRows(ctx context.Context, payoutID string, bankTransactionID, feeTransactionID *string) error
	// RowsByKeys maps those of keys rows of the account have (their own
	// key or one a source gave them) to the row's id.
	RowsByKeys(ctx context.Context, accountID string, keys []string) (map[string]string, error)
}

// LineLink is what a payout line got linked to.
type LineLink struct {
	LineID           string
	InvoicePaymentID *string
	TransactionID    *string
}
