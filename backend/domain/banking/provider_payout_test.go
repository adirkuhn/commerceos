package banking

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfile"
)

var provider = Account{ID: "acc-p", TenantID: "t1", Kind: KindPaymentProvider, Provider: ProviderStripe, Currency: "EUR", Active: true}

func TestProviderPayout_Totals(t *testing.T) {
	p := ProviderPayout{Lines: []PayoutLine{
		{Kind: bankfile.PayoutCharge, GrossMinor: 10000, FeeMinor: 165},
		{Kind: bankfile.PayoutCharge, GrossMinor: 5000, FeeMinor: 95},
		{Kind: bankfile.PayoutRefund, GrossMinor: -2000},
		{Kind: bankfile.PayoutDispute, GrossMinor: -3000, FeeMinor: 1500},
		{Kind: bankfile.PayoutFee, GrossMinor: -200},
		{Kind: bankfile.PayoutOther, GrossMinor: 100},
	}}
	got := p.Totals()
	want := PayoutTotals{ChargesMinor: 15000, RefundsMinor: -2000, DisputesMinor: -3000, OtherMinor: 100, FeesMinor: 1960, NetMinor: 8140, Lines: 6}
	if got != want {
		t.Errorf("totals = %+v, want %+v", got, want)
	}
	if got.ChargesMinor+got.RefundsMinor+got.DisputesMinor+got.OtherMinor-got.FeesMinor != got.NetMinor {
		t.Error("totals do not add up to the net")
	}
}

func TestPayoutsFromFile(t *testing.T) {
	d := time.Date(2026, 11, 4, 13, 0, 0, 0, time.UTC)
	in := []bankfile.Payout{
		{ID: " po_1 ", Date: d, Currency: "EUR", Lines: []bankfile.PayoutLine{
			{ID: "txn_1", Kind: bankfile.PayoutCharge, Date: d, Gross: 1000, Fee: 30, Description: "  Order\n 1 ", PaymentRef: "pi_1"}}},
		{ID: "po_empty", Date: d},
	}
	got, skipped, err := PayoutsFromFile(provider, in, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 0 {
		t.Errorf("skipped = %+v", skipped)
	}
	if len(got) != 1 {
		t.Fatalf("payouts = %d", len(got))
	}
	p := got[0]
	if p.ExternalID != "po_1" || p.AccountID != "acc-p" || p.TenantID != "t1" || !p.PaidOn.Equal(time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("payout = %+v", p)
	}
	if l := p.Lines[0]; l.ExternalID != "txn_1" || l.Description != "Order 1" || l.NetMinor() != 970 || l.PaymentRef != "pi_1" {
		t.Errorf("line = %+v", l)
	}
}

func TestPayoutsFromFile_Refusals(t *testing.T) {
	d := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	line := bankfile.PayoutLine{ID: "x", Kind: bankfile.PayoutCharge, Date: d, Gross: 1}
	bank := provider
	bank.Kind, bank.Provider = KindBank, ""
	inactive := provider
	inactive.Active = false
	cases := []struct {
		name string
		a    Account
		in   []bankfile.Payout
		want error
	}{
		{"bank account", bank, []bankfile.Payout{{ID: "p", Lines: []bankfile.PayoutLine{line}}}, ErrPayoutsNotProvider},
		{"inactive", inactive, []bankfile.Payout{{ID: "p", Lines: []bankfile.PayoutLine{line}}}, ErrInactive},
		{"only another currency", provider, []bankfile.Payout{{ID: "p", Currency: "USD", Lines: []bankfile.PayoutLine{line}}}, ErrCurrencyMismatch},
		{"line currency", provider, []bankfile.Payout{{ID: "p", Lines: []bankfile.PayoutLine{{ID: "x", Currency: "GBP", Gross: 1}}}}, ErrCurrencyMismatch},
		{"nothing", provider, nil, ErrPayoutsEmpty},
	}
	for _, c := range cases {
		if _, _, err := PayoutsFromFile(c.a, c.in, d); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

// A report with payouts in several currencies: those in the account's
// are read, the others skipped and named (#180).
func TestPayoutsFromFile_SkipsPayoutsInOtherCurrencies(t *testing.T) {
	d := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	line := func(id, ccy string) bankfile.PayoutLine {
		return bankfile.PayoutLine{ID: id, Kind: bankfile.PayoutCharge, Date: d, Gross: 1000, Currency: ccy}
	}
	in := []bankfile.Payout{
		{ID: "po_eur", Date: d, Currency: "EUR", Lines: []bankfile.PayoutLine{line("a", "EUR")}},
		{ID: "po_usd", Date: d, Currency: "USD", Lines: []bankfile.PayoutLine{line("b", "USD")}},
		{ID: "po_mixed", Date: d, Lines: []bankfile.PayoutLine{line("c", "EUR"), line("d", "GBP")}},
	}
	got, skipped, err := PayoutsFromFile(provider, in, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ExternalID != "po_eur" {
		t.Fatalf("payouts = %+v", got)
	}
	want := []SkippedPayout{{ExternalID: "po_usd", Currency: "USD", Reason: SkipOtherCurrency}, {ExternalID: "po_mixed", Currency: "GBP", Reason: SkipOtherCurrency}}
	if len(skipped) != 2 || skipped[0] != want[0] || skipped[1] != want[1] {
		t.Errorf("skipped = %+v, want %+v", skipped, want)
	}
}

// #329: a Revolut statement starting in the middle of a payout holds only
// part of it: left out, not booked short.
func TestPayoutsFromFile_SkipsIncompletePayouts(t *testing.T) {
	d := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	line := bankfile.PayoutLine{ID: "a", Kind: bankfile.PayoutCharge, Date: d, Gross: 1000, Currency: "EUR"}
	part := bankfile.Payout{ID: "po_part", Date: d, Currency: "EUR", Lines: []bankfile.PayoutLine{line}, Incomplete: true}
	whole := bankfile.Payout{ID: "po_whole", Date: d, Currency: "EUR", Lines: []bankfile.PayoutLine{line}}
	got, skipped, err := PayoutsFromFile(provider, []bankfile.Payout{part, whole}, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ExternalID != "po_whole" {
		t.Fatalf("payouts = %+v", got)
	}
	if len(skipped) != 1 || skipped[0] != (SkippedPayout{ExternalID: "po_part", Currency: "EUR", Reason: SkipIncomplete}) {
		t.Errorf("skipped = %+v", skipped)
	}
	if _, _, err := PayoutsFromFile(provider, []bankfile.Payout{part}, d); !errors.Is(err, ErrPayoutsIncomplete) {
		t.Errorf("only a part: err = %v, want ErrPayoutsIncomplete", err)
	}
}

type knownPayouts map[string]string

func (k knownPayouts) KnownPayouts(_ context.Context, _ string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if v, ok := k[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}
func (knownPayouts) AddPayouts(context.Context, []ProviderPayout) error { return nil }
func (knownPayouts) ListPayouts(context.Context, string, int, int) ([]PayoutSummary, int, error) {
	return nil, 0, nil
}
func (knownPayouts) GetPayout(context.Context, string) (*ProviderPayout, error) { return nil, nil }
func (knownPayouts) PayoutsByIDs(context.Context, []string) ([]ProviderPayout, error) {
	return nil, nil
}
func (knownPayouts) ImportPayouts(context.Context, string) ([]string, error) { return nil, nil }

func TestPayoutFinder(t *testing.T) {
	f := PayoutFinder{Repo: knownPayouts{"po_2": "id-2"}}
	got, err := f.FindExisting(context.Background(), []ProviderPayout{{AccountID: "a", ExternalID: "po_1"}, {AccountID: "a", ExternalID: "po_2"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Index != 1 || got[0].ID != "id-2" {
		t.Errorf("got %+v", got)
	}
	if none, _ := f.FindExisting(context.Background(), nil); none != nil {
		t.Errorf("none = %+v", none)
	}
}
