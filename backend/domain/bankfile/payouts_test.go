package bankfile

import (
	"errors"
	"testing"
)

// stripeItemized is a payout reconciliation report (itemized) with the
// default columns plus the optional payment ids, all made up.
const stripeItemized = "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,available_on,currency,gross,fee,net,reporting_category,description,payment_intent_id,charge_id\n" +
	"po_TEST1,2026-11-04 00:00:00,txn_A1,2026-11-01 10:12:00,2026-11-03 00:00:00,eur,100.00,1.65,98.35,charge,Order 1001,pi_A1,ch_A1\n" +
	"po_TEST1,2026-11-04 00:00:00,txn_A2,2026-11-01 11:00:00,2026-11-03 00:00:00,eur,50.00,0.95,49.05,charge,Order 1002,pi_A2,ch_A2\n" +
	"po_TEST1,2026-11-04 00:00:00,txn_A3,2026-11-02 09:00:00,2026-11-03 00:00:00,eur,-20.00,0.00,-20.00,refund,REFUND FOR CHARGE,pi_A2,ch_A2\n" +
	"po_TEST2,2026-11-11 00:00:00,txn_B1,2026-11-08 15:30:00,2026-11-10 00:00:00,eur,80.00,1.37,78.63,charge,Order 1003,,\n" +
	"po_TEST2,2026-11-11 00:00:00,txn_B2,2026-11-09 08:00:00,2026-11-10 00:00:00,eur,-80.00,15.00,-95.00,dispute,Chargeback,,ch_B9\n" +
	"po_TEST2,2026-11-11 00:00:00,txn_B3,2026-11-10 08:00:00,2026-11-10 00:00:00,eur,-2.00,0.00,-2.00,fee,Radar fee,,\n"

func TestParsePayouts_StripeItemized(t *testing.T) {
	got, format, err := ParsePayouts([]byte("\xef\xbb\xbf" + stripeItemized))
	if err != nil {
		t.Fatal(err)
	}
	if format != StripePayouts {
		t.Errorf("format = %q", format)
	}
	if len(got) != 2 {
		t.Fatalf("payouts = %d, want 2", len(got))
	}
	p := got[0]
	if p.ID != "po_TEST1" || !p.Date.Equal(day("2026-11-04")) || p.Currency != "EUR" || len(p.Lines) != 3 {
		t.Fatalf("first payout = %+v", p)
	}
	l := p.Lines[0]
	if l.ID != "txn_A1" || l.Kind != PayoutCharge || l.Gross != 10000 || l.Fee != 165 || l.PaymentRef != "pi_A1" ||
		l.ChargeRef != "ch_A1" || !l.Date.Equal(day("2026-11-01")) || l.Description != "Order 1001" {
		t.Errorf("first line = %+v", l)
	}
	if r := p.Lines[2]; r.Kind != PayoutRefund || r.Gross != -2000 || r.Fee != 0 {
		t.Errorf("refund = %+v", r)
	}
	q := got[1]
	if q.ID != "po_TEST2" || len(q.Lines) != 3 || q.Lines[1].Kind != PayoutDispute || q.Lines[1].Fee != 1500 ||
		q.Lines[2].Kind != PayoutFee || q.Lines[2].Gross != -200 {
		t.Errorf("second payout = %+v", q)
	}
}

func TestParsePayouts_StripeSkipsRowsWithoutPayoutAndThePayoutItself(t *testing.T) {
	data := "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,net,reporting_category\n" +
		",,txn_X,2026-11-01 10:00:00,eur,10.00,0.30,9.70,charge\n" +
		"po_X,2026-11-04,txn_P,2026-11-04 00:00:00,eur,-9.70,0.00,-9.70,payout\n" +
		"po_X,2026-11-04,txn_Y,2026-11-02 10:00:00,eur,10.00,0.30,9.70,charge\n"
	got, _, err := ParsePayouts([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Lines) != 1 || got[0].Lines[0].ID != "txn_Y" {
		t.Errorf("got %+v", got)
	}
}

func TestParsePayouts_StripeMissingColumn(t *testing.T) {
	data := "automatic_payout_id,balance_transaction_id,created,currency,gross,net,reporting_category\npo_X,txn_Y,2026-11-02,eur,10.00,9.70,charge\n"
	if _, _, err := ParsePayouts([]byte(data)); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}

func TestParsePayouts_UnknownFormat(t *testing.T) {
	if _, _, err := ParsePayouts([]byte("date,amount\n2026-11-01,1.00\n")); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("err = %v", err)
	}
}

func TestParsePayouts_StripeBadAmount(t *testing.T) {
	data := "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,net,reporting_category\n" +
		"po_X,2026-11-04,txn_Y,2026-11-02,eur,ten,0.30,9.70,charge\n"
	_, _, err := ParsePayouts([]byte(data))
	var row *RowError
	if !errors.As(err, &row) || row.Row != 2 {
		t.Errorf("err = %v, want a row error on row 2", err)
	}
}

func TestParseMappedPayouts(t *testing.T) {
	data := []byte("Settlement;Date;Amount;Fee;Order;Note\n" +
		"S-1;01.11.2026;100,00;1,50;ORD-1;Card\n" +
		"S-1;02.11.2026;-20,00;;ORD-2;Refund\n" +
		"S-1;02.11.2026;0,00;0,25;;Monthly fee\n" +
		";03.11.2026;5,00;0,10;ORD-3;Not settled yet\n" +
		"S-2;05.11.2026;30,00;0,45;ORD-4;Card\n" +
		"S-2;05.11.2026;30,00;0,45;ORD-4;Card\n")
	m := CSVMapping{Delimiter: ';', DecimalComma: true, DateFormat: "dd.mm.yyyy", SkipRows: 1, Date: 1, Amount: col(2),
		Reference: col(4), Description: col(5), Payout: col(0), Fee: col(3)}

	got, err := ParseMappedPayouts(data, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("payouts = %d, want 2: %+v", len(got), got)
	}
	s1 := got[0]
	if s1.ID != "S-1" || !s1.Date.Equal(day("2026-11-02")) || len(s1.Lines) != 3 {
		t.Fatalf("S-1 = %+v", s1)
	}
	if l := s1.Lines[0]; l.Kind != PayoutCharge || l.Gross != 10000 || l.Fee != 150 || l.PaymentRef != "ORD-1" || l.ID == "" {
		t.Errorf("charge = %+v", l)
	}
	if l := s1.Lines[1]; l.Kind != PayoutRefund || l.Gross != -2000 {
		t.Errorf("refund = %+v", l)
	}
	if l := s1.Lines[2]; l.Kind != PayoutFee || l.Fee != 25 {
		t.Errorf("fee = %+v", l)
	}
	s2 := got[1]
	if len(s2.Lines) != 2 || s2.Lines[0].ID == s2.Lines[1].ID {
		t.Errorf("two equal rows must keep two ids: %+v", s2.Lines)
	}
	again, _ := ParseMappedPayouts(data, m)
	if again[1].Lines[1].ID != s2.Lines[1].ID {
		t.Error("line ids must be stable across readings")
	}
}

func TestParseMappedPayouts_NeedsPayoutColumn(t *testing.T) {
	m := CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", Date: 0, Amount: col(1)}
	if _, err := ParseMappedPayouts([]byte("2026-11-01,1.00\n"), m); !errors.Is(err, ErrInvalidMapping) {
		t.Errorf("err = %v", err)
	}
}

func TestCSVMapping_PayoutColumnsMustNotBeNegative(t *testing.T) {
	m := CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", Date: 0, Amount: col(1), Payout: col(-1)}
	if err := m.Validate(); !errors.Is(err, ErrInvalidMapping) {
		t.Errorf("err = %v", err)
	}
}

// A failed refund puts money back on the balance: it is not the refund
// (nor a payment) and is left for the shop to match, never linked by
// amount (#180).
func TestParsePayouts_StripeRefundFailureIsNoRefund(t *testing.T) {
	data := "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,reporting_category,description,payment_intent_id\n" +
		"po_F,2026-11-04,txn_r,2026-11-01,eur,-20.00,0.00,refund,Refund,pi_1\n" +
		"po_F,2026-11-04,txn_f,2026-11-02,eur,20.00,0.00,refund_failure,Refund failed,pi_1\n"
	got, _, err := ParsePayouts([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if k := got[0].Lines[0].Kind; k != PayoutRefund {
		t.Errorf("refund kind = %q", k)
	}
	if k := got[0].Lines[1].Kind; k != PayoutOther {
		t.Errorf("refund_failure kind = %q, want other", k)
	}
}

// A mapped report's type column tells chargebacks, refunds and fees from
// payments; without it the amount's sign does (#180).
func TestParseMappedPayouts_TypeColumn(t *testing.T) {
	data := []byte("Settlement,Date,Amount,Fee,Type\n" +
		"S-1,2026-11-01,100.00,1.50,PAYMENT\n" +
		"S-1,2026-11-02,-30.00,15.00,CHARGEBACK\n" +
		"S-1,2026-11-02,30.00,0.00,Chargeback reversal\n" +
		"S-1,2026-11-02,-20.00,0.00,REFUND\n" +
		"S-1,2026-11-03,-2.00,0.00,FEE\n" +
		"S-1,2026-11-03,-5.00,0.00,Dispute\n")
	m := CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1, Date: 1, Amount: col(2), Payout: col(0), Fee: col(3), Type: col(4)}
	got, err := ParseMappedPayouts(data, m)
	if err != nil {
		t.Fatal(err)
	}
	want := []PayoutKind{PayoutCharge, PayoutDispute, PayoutDispute, PayoutRefund, PayoutFee, PayoutDispute}
	for i, l := range got[0].Lines {
		if l.Kind != want[i] {
			t.Errorf("line %d kind = %q, want %q", i, l.Kind, want[i])
		}
	}
	m.Type = col(-1)
	if err := m.Validate(); !errors.Is(err, ErrInvalidMapping) {
		t.Errorf("negative type column: err = %v", err)
	}
}
