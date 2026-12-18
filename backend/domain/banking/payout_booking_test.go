package banking

import (
	"reflect"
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

func TestPairPayoutRows(t *testing.T) {
	payout := func(id string, day int, net int64) ProviderPayout {
		return ProviderPayout{ID: id, AccountID: "stripe", PaidOn: d(day), Lines: []PayoutLine{{GrossMinor: net}}}
	}
	row := func(id string, day int, amount, linked int64) PayoutRowCandidate {
		return PayoutRowCandidate{Transaction: Transaction{ID: id, BookingDate: d(day), AmountMinor: amount, LinkedMinor: linked, CreatedAt: d(day)}}
	}
	pair := func(ps []ProviderPayout, rs ...PayoutRowCandidate) map[int]string {
		out := map[int]string{}
		for i, c := range PairPayoutRows(ps, map[string][]PayoutRowCandidate{"stripe": rs}) {
			out[i] = c.ID
		}
		return out
	}
	one := []ProviderPayout{payout("p1", 4, 7835)}
	far, other, elsewhere := row("far", 20, 7835, 0), row("other-amount", 5, 7800, 0), row("matched-elsewhere", 5, 7835, 7835)
	if got := pair(one, far, other, elsewhere, row("next-day", 5, 7835, 0)); !reflect.DeepEqual(got, map[int]string{0: "next-day"}) {
		t.Errorf("the one row that fits: %v", got)
	}
	if got := pair(one, row("next-day", 5, 7835, 0), row("later", 7, 7835, 0)); len(got) != 0 {
		t.Errorf("two rows fit: never guess, not even the closest: %v", got)
	}
	two := []ProviderPayout{payout("p1", 4, 7835), payout("p2", 6, 7835)}
	if got := pair(two, row("a", 6, 7835, 0)); len(got) != 0 {
		t.Errorf("a row that fits two payouts: %v", got)
	}

	byHand := row("by-hand", 8, 7835, 7835)
	byHand.AllocatedToProvider = true
	claimed := row("claimed", 5, 7835, 7835)
	claimed.AllocatedToProvider, claimed.Claimed = true, true
	if got := pair(one, row("next-day", 5, 7835, 0), byHand, claimed); !reflect.DeepEqual(got, map[int]string{0: "by-hand"}) {
		t.Errorf("the row matched by hand to the provider is the shop's own pick: adopted: %v", got)
	}
	byHand2 := byHand
	byHand2.ID = "by-hand-2"
	if got := pair(one, byHand, byHand2); len(got) != 0 {
		t.Errorf("two rows matched by hand: %v", got)
	}
	if got := pair([]ProviderPayout{payout("p0", 4, 0)}, row("zero", 4, 0, 0)); len(got) != 0 {
		t.Errorf("no net, no row: %v", got)
	}
}

func TestPairArrivedRows(t *testing.T) {
	payout := func(id, account string, day int, net int64) ProviderPayout {
		return ProviderPayout{ID: id, AccountID: account, PaidOn: d(day), Lines: []PayoutLine{{GrossMinor: net}}}
	}
	row := func(id string, day int, amount, linked int64) PayoutRowCandidate {
		return PayoutRowCandidate{Transaction: Transaction{ID: id, BookingDate: d(day), AmountMinor: amount, LinkedMinor: linked}}
	}
	ids := func(got map[int]PayoutRowCandidate) map[int]string {
		out := map[int]string{}
		for i, c := range got {
			out[i] = c.ID
		}
		return out
	}

	ps := []ProviderPayout{payout("p1", "stripe", 4, 7835), payout("p2", "stripe", 10, 5000)}
	rows := map[string][]PayoutRowCandidate{"stripe": {row("new", 5, 7835, 0), row("old", 11, 5000, 0), row("far", 20, 7835, 0)}}
	got := PairArrivedRows(ps, rows, map[string]bool{"new": true, "far": true})
	if want := map[int]string{0: "new"}; !reflect.DeepEqual(ids(got), want) {
		t.Errorf("only arrived rows are matched: got %v, want %v", ids(got), want)
	}

	// Two arrived rows fit one payout: never guess.
	rows = map[string][]PayoutRowCandidate{"stripe": {row("a", 5, 7835, 0), row("b", 6, 7835, 0)}}
	if got := PairArrivedRows(ps[:1], rows, map[string]bool{"a": true, "b": true}); len(got) != 0 {
		t.Errorf("two rows for one payout: %v", ids(got))
	}
	// An older row that fits too makes it as unsure.
	rows = map[string][]PayoutRowCandidate{"stripe": {row("a", 5, 7835, 0), row("older", 3, 7835, 0)}}
	if got := PairArrivedRows(ps[:1], rows, map[string]bool{"a": true}); len(got) != 0 {
		t.Errorf("an older row fits too: %v", ids(got))
	}
	// One row fits two payouts (another provider's too): never guess.
	two := []ProviderPayout{payout("p1", "stripe", 4, 7835), payout("p3", "revolut", 5, 7835)}
	rows = map[string][]PayoutRowCandidate{"stripe": {row("a", 6, 7835, 0)}, "revolut": {row("a", 6, 7835, 0)}}
	if got := PairArrivedRows(two, rows, map[string]bool{"a": true}); len(got) != 0 {
		t.Errorf("one row for two payouts: %v", ids(got))
	}

	// Rows matched elsewhere or claimed by another payout don't fit; a
	// row matched by hand to the provider does (it is the payout's).
	claimed := row("claimed", 5, 7835, 7835)
	claimed.AllocatedToProvider, claimed.Claimed = true, true
	rows = map[string][]PayoutRowCandidate{"stripe": {row("a", 5, 7835, 0), row("elsewhere", 5, 7835, 7835), claimed}}
	if got := PairArrivedRows(ps[:1], rows, map[string]bool{"a": true}); !reflect.DeepEqual(ids(got), map[int]string{0: "a"}) {
		t.Errorf("rows matched elsewhere don't count: %v", ids(got))
	}
	byHand := row("by-hand", 5, 7835, 7835)
	byHand.AllocatedToProvider = true
	rows = map[string][]PayoutRowCandidate{"stripe": {row("a", 5, 7835, 0), byHand}}
	if got := PairArrivedRows(ps[:1], rows, map[string]bool{"a": true}); len(got) != 0 {
		t.Errorf("a row matched by hand fits too: %v", ids(got))
	}

	// A payout with a bank row, or no net, is not matched.
	done := payout("p1", "stripe", 4, 7835)
	done.BankTransactionID = new(string)
	rows = map[string][]PayoutRowCandidate{"stripe": {row("a", 5, 7835, 0)}}
	if got := PairArrivedRows([]ProviderPayout{done, payout("p0", "stripe", 4, 0)}, rows, map[string]bool{"a": true}); len(got) != 0 {
		t.Errorf("payouts already matched: %v", ids(got))
	}
}
