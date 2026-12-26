package oms

import (
	"fmt"
	"strings"
	"time"
)

// DispatchMode is why the route's refunds were read: to send the refund
// (the job, for a pending one) or only to check it (check by hand, "Check
// again"). A check never sends.
type DispatchMode int

const (
	ModeSend DispatchMode = iota
	ModeCheck
)

// DecisionKind is what to do with a refund after reading its route.
type DecisionKind string

const (
	// DecideSend: nothing in the route is or could be this refund, and
	// what is left to refund covers it: send it.
	DecideSend DecisionKind = "send"
	// DecideMatched: the route paid it already (our reference, our
	// amount): paid automatically, nothing sent.
	DecideMatched DecisionKind = "matched"
	// DecideWait: the route holds our refund as pending, or a request
	// sent last may still be handled: leave it pending until Until.
	DecideWait DecisionKind = "wait"
	// DecideCheckByHand: unclear (Outcome says why); nothing sent.
	DecideCheckByHand DecisionKind = "check_by_hand"
	// DecideFail: it must not be sent (Reason says why); no retry by itself.
	DecideFail DecisionKind = "fail"
	// DecideNoneFound: a check found nothing that could be this refund,
	// long enough after the last attempt: "Try again" may be offered.
	DecideNoneFound DecisionKind = "none_found"
	// DecideByHand: staff pay it back themselves (Reason says why): the
	// route's policy says so now, or the route recorded it without moving
	// money as the shop asked (Channel). Nothing more is sent.
	DecideByHand DecisionKind = "by_hand"
)

// DispatchInput is everything DecideDispatch looks at. Others are the
// order's refunds (Refund itself among them or not); Channel what the
// route read for the order just now.
type DispatchInput struct {
	Mode    DispatchMode
	Order   SalesOrder
	Refund  SalesOrderRefund
	Others  SalesOrderRefunds
	Channel ChannelRefunds
	Now     time.Time
}

// DispatchDecision is DecideDispatch's answer.
type DispatchDecision struct {
	Kind DecisionKind
	// Outcome is why it is checked by hand (DecideCheckByHand).
	Outcome CheckOutcome
	// Reason is said to staff: why it failed, or what is unclear.
	Reason string
	// Channel is the route's refund that is ours (DecideMatched,
	// DecideWait on a pending one, CheckAmountDiffers, CheckNotPaid).
	Channel *ChannelRefund
	// Candidates are the route's refunds that could be this one
	// (CheckCandidate): Match one, or confirm they are different.
	Candidates []ChannelRefund
	// Remaining is what was left to refund, this refund not counted.
	Remaining int64
	// Until is when to look again (DecideWait).
	Until *time.Time
}

// pendingRecheck is how long a refund the provider holds as pending waits
// before the job reads it again.
const pendingRecheck = 15 * time.Minute

// DecideDispatch decides, from a fresh read of the route, whether a refund
// is sent, matched to the route's refund, or left to staff. It never says
// send when the route has or may have a refund that is this one, when the
// order is not paid (or was cancelled or refunded), or when what is left
// to refund -- paid, minus every refund made, also in the channel's own
// admin, pending and unclear ones included -- does not cover it.
func DecideDispatch(in DispatchInput) DispatchDecision {
	r := in.Refund
	if r.AmountMinorUnits <= 0 {
		return fail("there is nothing to pay back: the amount is not above zero")
	}
	if !strings.EqualFold(r.CurrencyCode, in.Order.CurrencyCode) ||
		(in.Channel.CurrencyCode != "" && !strings.EqualFold(r.CurrencyCode, in.Channel.CurrencyCode)) {
		return fail(fmt.Sprintf("the refund is in %s, the order was paid in %s", r.CurrencyCode, firstNonEmpty(in.Channel.CurrencyCode, in.Order.CurrencyCode)))
	}
	if d, ok := decideOwn(in); ok {
		return d
	}
	if candidates := candidatesFor(in); len(candidates) > 0 {
		return DispatchDecision{Kind: DecideCheckByHand, Outcome: CheckCandidate, Candidates: candidates,
			Reason: fmt.Sprintf("the channel has %d refund(s) of %s not linked to any refund here: match one, or confirm it is a different refund", len(candidates), FormatMinorUnits(r.AmountMinorUnits, r.CurrencyCode))}
	}
	if !in.Order.MakesPayingCustomer() {
		return fail("the order is not paid, or it was cancelled or refunded in full")
	}
	remaining := RefundRemaining(in)
	if r.AmountMinorUnits > remaining {
		d := fail(fmt.Sprintf("only %s is left to refund on this order", FormatMinorUnits(max(remaining, 0), r.CurrencyCode)))
		d.Remaining = remaining
		return d
	}
	if r.LastAttemptAt != nil && in.Now.Before(r.LastAttemptAt.Add(RefundRecheckWait)) {
		until := r.LastAttemptAt.Add(RefundRecheckWait)
		if in.Mode == ModeCheck {
			return DispatchDecision{Kind: DecideCheckByHand, Outcome: CheckTooSoon, Remaining: remaining, Until: &until,
				Reason: "no refund found yet, but the last request may still be handled: check again after " + until.UTC().Format("15:04") + " UTC"}
		}
		return DispatchDecision{Kind: DecideWait, Remaining: remaining, Until: &until}
	}
	if in.Mode == ModeCheck {
		return DispatchDecision{Kind: DecideNoneFound, Remaining: remaining}
	}
	return DispatchDecision{Kind: DecideSend, Remaining: remaining}
}

// decideOwn handles the route's refunds that carry this refund's id or
// its stored reference. A failed one counts only when it is the one being
// followed (the reference stored), or in a check: an older try that
// failed is left behind by "Try again".
func decideOwn(in DispatchInput) (DispatchDecision, bool) {
	r := in.Refund
	var live []ChannelRefund
	var failed *ChannelRefund
	for _, c := range in.Channel.Refunds {
		if !isOwn(c, r) {
			continue
		}
		if c.Status == ChannelRefundFailed {
			if in.Mode == ModeCheck || (r.ChannelRefundReference != "" && c.Reference == r.ChannelRefundReference) {
				c := c
				failed = &c
			}
			continue
		}
		live = append(live, c)
	}
	switch {
	case len(live) > 1:
		return DispatchDecision{Kind: DecideCheckByHand, Outcome: CheckAmountDiffers,
			Reason: fmt.Sprintf("the channel has %d refunds for this one refund", len(live))}, true
	case len(live) == 1:
		c := live[0]
		switch {
		case c.Status == ChannelRefundPending:
			until := in.Now.Add(pendingRecheck)
			return DispatchDecision{Kind: DecideWait, Channel: &c, Until: &until}, true
		case c.Status == ChannelRefundRecordedOnly:
			return DispatchDecision{Kind: DecideCheckByHand, Outcome: CheckNotPaid, Channel: &c,
				Reason: "the channel recorded refund " + c.Reference + " without paying it: confirm how it was paid"}, true
		case c.AmountMinorUnits != r.AmountMinorUnits:
			return DispatchDecision{Kind: DecideCheckByHand, Outcome: CheckAmountDiffers, Channel: &c,
				Reason: fmt.Sprintf("the channel paid %s, the refund is %s", FormatMinorUnits(c.AmountMinorUnits, c.CurrencyCode), FormatMinorUnits(r.AmountMinorUnits, r.CurrencyCode))}, true
		}
		return DispatchDecision{Kind: DecideMatched, Channel: &c}, true
	case failed != nil:
		return DispatchDecision{Kind: DecideFail, Channel: failed, Reason: "the channel's refund " + failed.Reference + " failed"}, true
	}
	return DispatchDecision{}, false
}

func isOwn(c ChannelRefund, r SalesOrderRefund) bool {
	return (c.OurRefundID != "" && c.OurRefundID == r.ID) || (r.ChannelRefundReference != "" && c.Reference == r.ChannelRefundReference)
}

// linkedToOther: the route's refund belongs to another refund of the order.
func linkedToOther(c ChannelRefund, r SalesOrderRefund, others SalesOrderRefunds) bool {
	for _, o := range others {
		if o.ID == r.ID {
			continue
		}
		if (c.OurRefundID != "" && c.OurRefundID == o.ID) || (o.ChannelRefundReference != "" && c.Reference == o.ChannelRefundReference) {
			return true
		}
	}
	return false
}

// candidatesFor are the route's refunds of this refund's amount that are
// linked to no refund here and not confirmed by staff as different.
func candidatesFor(in DispatchInput) []ChannelRefund {
	var out []ChannelRefund
	for _, c := range in.Channel.Refunds {
		if !c.MovesMoney() || isOwn(c, in.Refund) || linkedToOther(c, in.Refund, in.Others) || ignored(in.Refund, c.Reference) {
			continue
		}
		if c.OurRefundID != "" {
			// Ours, of a refund this database does not have (an older
			// backup was restored): it could be this one.
			out = append(out, c)
			continue
		}
		if c.AmountMinorUnits == in.Refund.AmountMinorUnits {
			out = append(out, c)
		}
	}
	return out
}

func ignored(r SalesOrderRefund, reference string) bool {
	for _, ref := range r.IgnoredChannelRefunds {
		if ref == reference && ref != "" {
			return true
		}
	}
	return false
}

// RefundRemaining is what is left to refund on the order before this
// refund: what the customer paid (the order's total, or less when the
// route says less was paid) minus every refund that moved or may move
// money -- the route's own (also made in its admin), and ours that are
// paid, pending, sent or unclear, or waiting and older than this one.
func RefundRemaining(in DispatchInput) int64 {
	r := in.Refund
	paid := in.Order.TotalMinorUnits
	if in.Channel.PaidMinorUnits != nil && *in.Channel.PaidMinorUnits < paid {
		paid = *in.Channel.PaidMinorUnits
	}
	var used int64
	counted := map[string]bool{}
	for _, o := range in.Others {
		if o.ID == r.ID || o.Dispatch() == DispatchNotNeeded || !countsAgainst(o, r, in.Now) {
			continue
		}
		amount := o.AmountMinorUnits
		for _, c := range in.Channel.Refunds {
			if c.MovesMoney() && ((c.OurRefundID != "" && c.OurRefundID == o.ID) || (o.ChannelRefundReference != "" && c.Reference == o.ChannelRefundReference)) {
				counted[c.Reference] = true
				if c.AmountMinorUnits > amount {
					amount = c.AmountMinorUnits
				}
			}
		}
		used += amount
	}
	for _, c := range in.Channel.Refunds {
		if !c.MovesMoney() || counted[c.Reference] || isOwn(c, r) {
			continue
		}
		used += c.AmountMinorUnits
	}
	return paid - used
}

// countsAgainst says whether another refund of the order is taken off what
// is left before r: one paid, being sent, sent or unclear always; one
// still waiting (pending, failed, by hand) only when it is older, so of
// two that do not both fit the older one is paid.
func countsAgainst(o, r SalesOrderRefund, now time.Time) bool {
	switch o.Dispatch() {
	case DispatchPaidAutomatically, DispatchPaidByHand, DispatchCheckByHand:
		return true
	}
	if o.InFlight(now) || o.ChannelRefundReference != "" || o.Attempts > 0 {
		return true
	}
	if o.CreatedAt.Equal(r.CreatedAt) {
		return o.ID < r.ID
	}
	return o.CreatedAt.Before(r.CreatedAt)
}

func fail(reason string) DispatchDecision {
	return DispatchDecision{Kind: DecideFail, Reason: reason}
}

// FormatMinorUnits is an amount for a message: "2.70 EUR". Integers only.
func FormatMinorUnits(minor int64, currency string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d %s", sign, minor/100, minor%100, strings.ToUpper(currency))
}

// DecideConfirmed is what a route's answer to a send means: paid (our
// amount), held as pending, failed, recorded without paying, or another
// amount. An answer without the route's own reference can't be followed:
// checked by hand.
func DecideConfirmed(r SalesOrderRefund, c ChannelRefund, now time.Time) DispatchDecision {
	if c.Reference == "" {
		return DispatchDecision{Kind: DecideCheckByHand, Outcome: CheckUnclear, Reason: "the channel answered without a refund reference"}
	}
	if c.OurRefundID == "" {
		c.OurRefundID = r.ID
	}
	r.ChannelRefundReference = c.Reference
	d, _ := decideOwn(DispatchInput{Mode: ModeSend, Refund: r, Channel: ChannelRefunds{Refunds: []ChannelRefund{c}}, Now: now})
	return d
}
