package banking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
)

func found(id string, on time.Time, amount, linked int64, name, desc string) banking.FoundTransaction {
	return banking.FoundTransaction{Transaction: banking.Transaction{ID: id, BookingDate: on, AmountMinor: amount, LinkedMinor: linked,
		CounterpartyName: name, Description: desc}, AccountName: "Main"}
}

// The document side ranks transactions with the scoring the bank side
// ranks documents with: a payment of the open amount three days after
// the invoice, from the customer, stands out.
func TestSuggestTransactions_ExactAmountFromTheCustomerNearTheInvoiceDate(t *testing.T) {
	issued := day
	due := day.AddDate(0, 0, 30)
	c := banking.Candidate{Kind: banking.TargetInvoice, ID: "inv-1", Number: "2026-0042", OpenMinor: 4210, Currency: "EUR",
		DueDate: &due, Date: &issued, PartyName: "Example Buyer BV"}
	ts := []banking.FoundTransaction{
		found("other-amount", day.AddDate(0, 0, 3), 4300, 0, "Example Buyer", "payment"),
		found("same", day.AddDate(0, 0, 3), 4210, 0, "Example Buyer", "payment"),
		found("stranger", day.AddDate(0, 0, 3), 4210, 0, "Someone Else", "payment"),
		found("money-out", day.AddDate(0, 0, 3), -4210, 0, "Example Buyer", "refund"),
		found("used", day.AddDate(0, 0, 3), 4210, 4210, "Example Buyer", "payment"),
	}

	got := banking.SuggestTransactions(c, ts, 8)

	require.NotEmpty(t, got)
	assert.Equal(t, "same", got[0].ID)
	assert.True(t, got[0].Best)
	assert.ElementsMatch(t, []banking.Reason{banking.ReasonAmount, banking.ReasonName, banking.ReasonDate}, got[0].Reasons)
	ids := []string{}
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	assert.NotContains(t, ids, "money-out", "money out does not pay an invoice")
	assert.NotContains(t, ids, "used", "nothing left of it")
	assert.NotContains(t, ids, "other-amount", "a name alone is not enough")
}

// Without the document's own date only the due date counts, as on the
// bank side.
func TestSuggestTransactions_NoBestWhenTwoAreAlike(t *testing.T) {
	due := day
	c := banking.Candidate{Kind: banking.TargetIncoming, ID: "doc-1", Reference: "INV-77", OpenMinor: 6050, Currency: "EUR",
		DueDate: &due, PartyName: "Example Cloud Ltd"}
	ts := []banking.FoundTransaction{
		found("a", day, -6050, 0, "Example Cloud", "hosting"),
		found("b", day.AddDate(0, 0, 1), -6050, 0, "Example Cloud", "hosting"),
	}

	got := banking.SuggestTransactions(c, ts, 8)

	require.Len(t, got, 2)
	assert.False(t, got[0].Best)
	assert.False(t, got[1].Best)
}

// Part of a transaction matched elsewhere: what is left of it counts.
func TestSuggestTransactions_WhatIsLeftOfATransaction(t *testing.T) {
	c := banking.Candidate{Kind: banking.TargetInvoice, ID: "inv-1", Number: "2026-0042", OpenMinor: 1000, Currency: "EUR"}
	ts := []banking.FoundTransaction{found("part", day, 3000, 2000, "X", "invoice 2026-0042")}

	got := banking.SuggestTransactions(c, ts, 8)

	require.Len(t, got, 1)
	assert.Contains(t, got[0].Reasons, banking.ReasonAmount)
	assert.Contains(t, got[0].Reasons, banking.ReasonNumber)
}

func TestSuggestTransactions_Limit(t *testing.T) {
	c := banking.Candidate{Kind: banking.TargetInvoice, ID: "inv-1", Number: "2026-0042", OpenMinor: 1000, Currency: "EUR"}
	var ts []banking.FoundTransaction
	for i := 0; i < 5; i++ {
		ts = append(ts, found(string(rune('a'+i)), day, 1000, 0, "X", "2026-0042"))
	}
	assert.Len(t, banking.SuggestTransactions(c, ts, 3), 3)
}

func TestMentionPatterns(t *testing.T) {
	c := banking.Candidate{Number: "2026-0042", Reference: "ab", RF: "RF18 2026 0042"}
	assert.Equal(t, []string{"20260042", "RF1820260042"}, c.Mentions())
}

// A text search needs three letters or digits: fewer search nothing.
func TestSearchKey(t *testing.T) {
	assert.Equal(t, "20260042", banking.SearchKey("2026-0042"))
	assert.Equal(t, "ABC", banking.SearchKey("a.b c"))
	assert.Equal(t, "", banking.SearchKey("ab"))
	assert.Equal(t, "", banking.SearchKey("a-b"))
	assert.Equal(t, "", banking.SearchKey("--"))
}
