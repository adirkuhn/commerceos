package banking

import (
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfile"
)

func d(day int) time.Time { return time.Date(2026, 11, day, 0, 0, 0, 0, time.UTC) }

func TestLinkPayments_ByReferenceThenAmountAndDate(t *testing.T) {
	already := "pay-0"
	lines := []PayoutLine{
		{Kind: bankfile.PayoutCharge, GrossMinor: 1000, OccurredOn: d(1), PaymentRef: "pi_1"},
		{Kind: bankfile.PayoutCharge, GrossMinor: 1000, OccurredOn: d(1)},
		{Kind: bankfile.PayoutRefund, GrossMinor: -400, OccurredOn: d(3)},
		{Kind: bankfile.PayoutDispute, GrossMinor: -1000, OccurredOn: d(3)},
		{Kind: bankfile.PayoutCharge, GrossMinor: 999, OccurredOn: d(1)},
		{Kind: bankfile.PayoutCharge, GrossMinor: 1000, OccurredOn: d(1), InvoicePaymentID: &already},
		{Kind: bankfile.PayoutCharge, GrossMinor: 700, OccurredOn: d(1)},
	}
	cands := []PaymentCandidate{
		{ID: "pay-a", PaidOn: d(1), AmountMinor: 1000},
		{ID: "pay-ref", PaidOn: d(9), AmountMinor: 1000, Refs: []string{"PI_1"}},
		{ID: "pay-refund", PaidOn: d(4), AmountMinor: -400},
		{ID: "pay-dispute", PaidOn: d(3), AmountMinor: -1000},
		{ID: "pay-far", PaidOn: d(10), AmountMinor: 700},
	}
	got := LinkPayments(lines, cands)
	want := map[int]string{0: "pay-ref", 1: "pay-a", 2: "pay-refund"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i, id := range want {
		if got[i] != id {
			t.Errorf("line %d = %q, want %q", i, got[i], id)
		}
	}
}

func TestLinkPayments_EachPaymentOnceClosestFirst(t *testing.T) {
	lines := []PayoutLine{
		{Kind: bankfile.PayoutCharge, GrossMinor: 500, OccurredOn: d(1)},
		{Kind: bankfile.PayoutCharge, GrossMinor: 500, OccurredOn: d(4)},
	}
	cands := []PaymentCandidate{{ID: "p4", PaidOn: d(4), AmountMinor: 500}, {ID: "p2", PaidOn: d(2), AmountMinor: 500}}
	got := LinkPayments(lines, cands)
	if got[0] != "p2" || got[1] != "p4" {
		t.Errorf("got %v", got)
	}
}

func TestNeedsRow(t *testing.T) {
	for _, c := range []struct {
		l    PayoutLine
		want bool
	}{
		{PayoutLine{Kind: bankfile.PayoutDispute, GrossMinor: -100}, true},
		{PayoutLine{Kind: bankfile.PayoutOther, GrossMinor: 5}, true},
		{PayoutLine{Kind: bankfile.PayoutCharge, GrossMinor: 100}, false},
		{PayoutLine{Kind: bankfile.PayoutRefund, GrossMinor: -100}, false},
		{PayoutLine{Kind: bankfile.PayoutFee, GrossMinor: -100}, false},
		{PayoutLine{Kind: bankfile.PayoutDispute, FeeMinor: 1500}, false},
	} {
		if got := NeedsRow(c.l); got != c.want {
			t.Errorf("%+v: %v", c.l, got)
		}
	}
}

func TestFeeAndLineRows(t *testing.T) {
	p := ProviderPayout{ExternalID: "po_1", PaidOn: d(4)}
	f := FeeRow(provider, p, 1960, d(5))
	if f.AmountMinor != -1960 || !f.BookingDate.Equal(d(4)) || f.Source != SourceFile || f.DedupeKey != "payout|po_1|fees" || f.AccountID != "acc-p" {
		t.Errorf("fee row = %+v", f)
	}
	l := LineRow(provider, p, PayoutLine{ExternalID: "txn_9", Kind: bankfile.PayoutDispute, GrossMinor: -3000, OccurredOn: d(2), Description: "Chargeback"}, d(5))
	if l.AmountMinor != -3000 || !l.BookingDate.Equal(d(2)) || l.DedupeKey != "payout|po_1|line|txn_9" || l.BankReference != "txn_9" {
		t.Errorf("line row = %+v", l)
	}
}

func TestFindPayoutRow(t *testing.T) {
	row := func(id string, day int, amount, linked int64) PayoutRowCandidate {
		return PayoutRowCandidate{Transaction: Transaction{ID: id, BookingDate: d(day), AmountMinor: amount, LinkedMinor: linked, CreatedAt: d(day)}}
	}
	cands := []PayoutRowCandidate{
		row("far", 20, 7835, 0),
		row("other-amount", 5, 7800, 0),
		row("matched-elsewhere", 5, 7835, 7835),
		row("later", 7, 7835, 0),
		row("next-day", 5, 7835, 0),
	}
	if got := FindPayoutRow(7835, d(4), cands, map[string]bool{}); got == nil || got.ID != "next-day" {
		t.Errorf("got %+v", got)
	}
	if got := FindPayoutRow(7835, d(4), cands, map[string]bool{"next-day": true}); got == nil || got.ID != "later" {
		t.Errorf("used rows are skipped: %+v", got)
	}
	byHand := row("by-hand", 8, 7835, 7835)
	byHand.AllocatedToProvider = true
	claimed := row("claimed", 5, 7835, 7835)
	claimed.AllocatedToProvider, claimed.Claimed = true, true
	if got := FindPayoutRow(7835, d(4), append(cands, byHand, claimed), map[string]bool{}); got == nil || got.ID != "by-hand" {
		t.Errorf("a row matched by hand to the provider is adopted first: %+v", got)
	}
	if got := FindPayoutRow(0, d(4), cands, nil); got != nil {
		t.Errorf("no net, no row: %+v", got)
	}
}
