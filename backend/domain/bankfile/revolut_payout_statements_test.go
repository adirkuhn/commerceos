package bankfile

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A merged payout statement as the Revolut payout sync writes it: the
// Merchant API's payout_statement_report CSV of each payout (columns as
// its published OpenAPI document lists them), each row led by the payout
// id. Amounts and ids are made up.
const revolutStatements = "payout_id,created_date,completed_date,payout_affected_date,affected_payout_amount,transaction_id,order_id,type,transaction_amount,transaction_currency,state,original_transaction_id,original_order_id,fee_amount,fee_currency,settlement_amount,settlement_currency,payout_total_amount,payout_date\n" +
	"po-1,2026-12-01T10:00:00Z,2026-12-01T10:00:05Z,2026-12-02T06:00:00Z,true,tx-sale-1,ord-1,Settlement,25.00,EUR,COMPLETED,,,0.40,EUR,24.60,EUR,34.20,2026-12-02T06:00:00Z\n" +
	"po-1,2026-12-01T11:00:00Z,2026-12-01T11:00:05Z,2026-12-02T06:00:00Z,true,tx-sale-2,ord-2,Settlement,12.00,EUR,COMPLETED,,,0.20,EUR,11.80,EUR,34.20,2026-12-02T06:00:00Z\n" +
	"po-1,2026-12-01T12:00:00Z,2026-12-01T12:00:05Z,2026-12-02T06:00:00Z,true,tx-refund-1,ord-3,Refund,-2.20,EUR,COMPLETED,tx-sale-0,ord-3,0.00,EUR,-2.20,EUR,34.20,2026-12-02T06:00:00Z\n" +
	"po-1,2026-12-01T13:00:00Z,2026-12-01T13:00:05Z,,false,tx-declined,ord-4,Settlement,9.00,EUR,DECLINED,,,0.00,EUR,0.00,EUR,34.20,2026-12-02T06:00:00Z\n" +
	"po-1,2026-12-02T06:00:00Z,2026-12-02T06:00:01Z,2026-12-02T06:00:00Z,true,tx-payout-1,,Payout,-34.20,EUR,COMPLETED,,,0.00,EUR,-34.20,EUR,34.20,2026-12-02T06:00:00Z\n" +
	"po-2,2026-12-02T09:00:00Z,2026-12-02T09:00:05Z,2026-12-03T06:00:00Z,true,tx-sale-3,ord-5,Settlement,10.00,EUR,COMPLETED,,,0.15,EUR,9.85,EUR,9.85,2026-12-03T06:00:00Z\n" +
	"po-2,2026-12-03T06:00:00Z,2026-12-03T06:00:01Z,2026-12-03T06:00:00Z,true,tx-payout-2,,Payout,-9.85,EUR,COMPLETED,,,0.00,EUR,-9.85,EUR,9.85,2026-12-03T06:00:00Z\n"

func TestParsePayouts_RevolutPayoutStatements(t *testing.T) {
	payouts, format, err := ParsePayouts([]byte(revolutStatements))

	require.NoError(t, err)
	assert.Equal(t, RevolutPayoutStatements, format)
	require.Len(t, payouts, 2)

	p := payouts[0]
	assert.Equal(t, "tx-payout-1", p.ID, "the payout's own ledger transfer, as the uploaded statement names it")
	assert.Equal(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), p.Date)
	assert.Equal(t, "EUR", p.Currency)
	assert.False(t, p.Incomplete)
	require.Len(t, p.Lines, 3, "the declined row and the payout itself are no movements")
	assert.Equal(t, PayoutLine{ID: "tx-sale-1", Kind: PayoutCharge, Date: time.Date(2026, 12, 1, 10, 0, 5, 0, time.UTC),
		Gross: 2500, Fee: 40, Currency: "EUR", Description: "Settlement", PaymentRef: "ord-1", ChargeRef: "tx-sale-1"}, p.Lines[0])
	assert.Equal(t, PayoutRefund, p.Lines[2].Kind)
	assert.Equal(t, int64(-220), p.Lines[2].Gross)
	assert.Equal(t, "ord-3", p.Lines[2].PaymentRef)
	assert.Equal(t, "tx-sale-0", p.Lines[2].ChargeRef, "a refund points at the sale it refunds")

	assert.Equal(t, "tx-payout-2", payouts[1].ID)
}

func TestParsePayouts_RevolutPayoutStatementsThatDoNotAddUpAreIncomplete(t *testing.T) {
	short := "payout_id,completed_date,affected_payout_amount,transaction_id,order_id,type,state,fee_amount,settlement_amount,settlement_currency,payout_total_amount,payout_date\n" +
		"po-9,2026-12-01T10:00:05Z,true,tx-1,ord-1,Settlement,COMPLETED,0.40,24.60,EUR,50.00,2026-12-02T06:00:00Z\n"

	payouts, _, err := ParsePayouts([]byte(short))

	require.NoError(t, err)
	require.Len(t, payouts, 1)
	assert.Equal(t, "po-9", payouts[0].ID, "without its payout row the payout keeps Revolut's payout id")
	assert.True(t, payouts[0].Incomplete, "24.60 is not the 50.00 paid out: never booked as complete")
}

func TestParsePayouts_RevolutPayoutStatementKinds(t *testing.T) {
	for typ, want := range map[string]PayoutKind{
		"Settlement": PayoutCharge, "Refund": PayoutRefund, "Customer dispute - withdrawal": PayoutDispute,
		"Customer dispute - won": PayoutDispute, "IC++ post-billing fee": PayoutFee, "Fee refund": PayoutFee,
		"Irreducible balance hold": PayoutOther, "Topup": PayoutOther,
	} {
		assert.Equal(t, want, revolutStatementKind(typ), typ)
	}
}

func TestPayoutFormat_RecognisesRevolutPayoutStatements(t *testing.T) {
	f, ok := PayoutFormat([]byte(revolutStatements))
	assert.True(t, ok)
	assert.Equal(t, RevolutPayoutStatements, f)
	assert.True(t, IsPayoutReport([]byte(revolutStatements)))
}
