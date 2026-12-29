package bankfile

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testdata/revolut_merchant_statement.csv has Revolut's real header and
// made-up rows: a payout the statement starts in the middle of, a whole
// payout (two sales, a refund) and a sale not paid out yet.
func TestParsePayouts_RevolutMerchantStatement(t *testing.T) {
	data, err := os.ReadFile("testdata/revolut_merchant_statement.csv")
	require.NoError(t, err)
	assert.True(t, IsPayoutReport(data))
	f, ok := PayoutFormat(data)
	assert.True(t, ok)
	assert.Equal(t, RevolutPayouts, f)
	ps, format, err := ParsePayouts(data)
	require.NoError(t, err)
	assert.Equal(t, RevolutPayouts, format)
	require.Len(t, ps, 2, "the sale after the last transfer is not paid out yet")

	assert.Equal(t, "po-1", ps[0].ID)
	assert.True(t, ps[0].Incomplete, "50.00 was on the balance before the statement starts")

	p := ps[1]
	assert.Equal(t, "po-2", p.ID)
	assert.False(t, p.Incomplete)
	assert.Equal(t, "EUR", p.Currency)
	assert.Equal(t, time.Date(2026, 12, 10, 2, 0, 0, 1000, time.UTC), p.Date)
	require.Len(t, p.Lines, 3)
	assert.Equal(t, PayoutLine{ID: "tx-b1", Kind: PayoutCharge, Date: time.Date(2026, 12, 4, 10, 0, 0, 1000, time.UTC), Gross: 3838, Fee: 58,
		Currency: "EUR", Description: "Settlement for jane@example.com", PaymentRef: "ord-b1", ChargeRef: "tx-b1"}, p.Lines[0])
	assert.Equal(t, int64(1099), p.Lines[1].Gross)
	assert.Equal(t, int64(11), p.Lines[1].Fee)
	refund := p.Lines[2]
	assert.Equal(t, PayoutRefund, refund.Kind)
	assert.Equal(t, int64(-399), refund.Gross)
	assert.Zero(t, refund.Fee)
	assert.Equal(t, "tx-b1", refund.ChargeRef, "the sale it refunds")
	var net int64
	for _, l := range p.Lines {
		net += l.Gross - l.Fee
	}
	assert.Equal(t, int64(4469), net, "what the transfer paid out")
}

func TestParsePayouts_RevolutMovementsThatDoNotAddUpAreIncomplete(t *testing.T) {
	head := "Date & Time Started (UTC),Date & Time Completed (UTC),State,Type,Description,Settlement currency,Settlement amount,FX fee,Processing fee,Balance,Transaction ID,Related transaction ID,Order ID\n"
	data := head +
		"x,2026-12-10 02:00:00,COMPLETED,Transfer,Merchant payout,EUR,-30.00,0.00,0.00,0.00,po-1,,\n" +
		"x,2026-12-05 10:00:00,DECLINED,Settlement,Declined,EUR,99.00,0.00,0.00,20.00,tx-x,,\n" +
		"x,2026-12-04 10:00:00,COMPLETED,Settlement,Sale,EUR,20.00,0.00,-0.30,20.00,tx-1,,ord-1\n"
	ps, _, err := ParsePayouts([]byte(data))
	require.NoError(t, err)
	require.Len(t, ps, 1)
	assert.Len(t, ps[0].Lines, 1, "a declined row is not on the balance")
	assert.True(t, ps[0].Incomplete, "20.00 of 30.00 paid out")
}

func TestParsePayouts_RevolutUnreadableRow(t *testing.T) {
	head := "Date & Time Completed (UTC),State,Type,Settlement amount,Processing fee,Balance,Transaction ID\n"
	_, _, err := ParsePayouts([]byte(head + "yesterday,COMPLETED,Settlement,1.00,0.00,1.00,tx-1\n"))
	var row *RowError
	require.ErrorAs(t, err, &row)
	assert.Equal(t, 2, row.Row)
}
