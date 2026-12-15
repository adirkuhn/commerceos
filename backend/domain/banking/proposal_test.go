package banking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// supplierBills are two open bills of the same supplier, both of 250.00
// and due on the payment's day; only the first is named in its text.
func supplierBills(due time.Time) []banking.Candidate {
	return []banking.Candidate{
		{Kind: banking.TargetIncoming, ID: "other", Reference: "2026-985940", OpenMinor: 25000, Currency: "EUR", DueDate: &due, PartyName: "Example Software B.V."},
		{Kind: banking.TargetIncoming, ID: "named", Reference: "2026-985941", OpenMinor: 25000, Currency: "EUR", DueDate: &due, PartyName: "Example Software B.V."},
	}
}

func TestSuggest_aNamedDocumentIsTheClearBest(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tx := banking.Transaction{ID: "tx", AmountMinor: -25000, BookingDate: day, CounterpartyName: "Example Software BV",
		Description: "Invoice 2026-985941"}

	got := banking.Suggest(tx, supplierBills(day), 8)

	require.Len(t, got, 2, "the other bill stays as another possibility")
	assert.Equal(t, "named", got[0].ID)
	assert.True(t, got[0].Best)
	assert.Equal(t, []banking.Reason{banking.ReasonNumber, banking.ReasonAmount, banking.ReasonName, banking.ReasonDate}, got[0].Reasons)
	assert.Equal(t, "other", got[1].ID)
	assert.False(t, got[1].Best)
}

func TestSuggest_noBestWhenTied(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tx := banking.Transaction{ID: "tx", AmountMinor: -25000, BookingDate: day, CounterpartyName: "Example Software BV", Description: "monthly"}

	got := banking.Suggest(tx, supplierBills(day), 8)

	require.Len(t, got, 2)
	assert.False(t, got[0].Best)
	assert.False(t, got[1].Best)
}

func TestSuggest_aReferenceRanksAboveMoreSmallerReasons(t *testing.T) {
	// The IBAN, name and date of the first add up to more points than the
	// number of the second, but only the second is named in the text.
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cands := []banking.Candidate{
		{Kind: banking.TargetInvoice, ID: "by-account", Number: "2026-0007", OpenMinor: 12100, DueDate: &day, PartyName: "Jan Voorbeeld",
			PartyIBAN: "NL91ABNA0417164300"},
		{Kind: banking.TargetInvoice, ID: "by-number", Number: "2026-0008", OpenMinor: 12100},
	}
	tx := banking.Transaction{AmountMinor: 12100, BookingDate: day, CounterpartyName: "J Voorbeeld", CounterpartyIBAN: "NL91ABNA0417164300",
		Description: "factuur 2026-0008"}

	got := banking.Suggest(tx, cands, 8)

	require.Len(t, got, 2)
	assert.Equal(t, "by-number", got[0].ID)
	assert.True(t, got[0].Best)
}

func TestProposal_clearWinner(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	iban := "NL91ABNA0417164300"
	inv := func(id, number string, open int64, party, partyIBAN string) banking.Candidate {
		return banking.Candidate{Kind: banking.TargetInvoice, ID: id, Number: number, RF: "", OpenMinor: open, Currency: "EUR",
			DueDate: &day, PartyName: party, PartyIBAN: partyIBAN}
	}
	cases := []struct {
		name  string
		tx    banking.Transaction
		cands []banking.Candidate
		want  string // "" is no proposal
	}{
		{
			name:  "number and amount",
			tx:    banking.Transaction{AmountMinor: 12100, Description: "Factuur 2026-0012", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", ""), inv("b", "2026-0013", 12100, "Jan Voorbeeld", "")},
			want:  "a",
		},
		{
			name: "rf and amount",
			tx:   banking.Transaction{AmountMinor: 12100, Description: "RF18 5390 0754 7034", BookingDate: day},
			cands: []banking.Candidate{
				{Kind: banking.TargetInvoice, ID: "rf", Number: "2026-0001", RF: "RF18539007547034", OpenMinor: 12100},
				inv("b", "2026-0002", 12100, "", ""),
			},
			want: "rf",
		},
		{
			name:  "iban and amount",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyIBAN: iban, CounterpartyName: "Jan Voorbeeld", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", iban), inv("b", "2026-0013", 12100, "Piet Proef", "")},
			want:  "a",
		},
		{
			// A card payment in a shop: no account number, no reference,
			// only the shop's name, the amount and the day.
			name:  "amount, name and a near date, the only such one",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyName: "Jan Voorbeeld 2186", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", ""), inv("b", "2026-0013", 12100, "Piet Proef", "")},
			want:  "a",
		},
		{
			name:  "amount, name and a near date, twice: not clear",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyName: "Jan Voorbeeld", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", ""), inv("b", "2026-0013", 12100, "Jan Voorbeeld", "")},
		},
		{
			name:  "amount and name, but due weeks away: not clear",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyName: "Jan Voorbeeld", BookingDate: day.AddDate(0, 0, 20)},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", "")},
		},
		{
			name:  "amount, name and date, but the text names another: not clear",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyName: "Jan Voorbeeld", Description: "2026-0013", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", ""), inv("b", "2026-0013", 5000, "", "")},
		},
		{
			name:  "amount, name and date against the party's own account: not clear",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyName: "Jan Voorbeeld", CounterpartyIBAN: iban, BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", ""), inv("b", "2026-0013", 12100, "", iban)},
		},
		{
			name:  "number without the amount: not clear",
			tx:    banking.Transaction{AmountMinor: 5000, Description: "Factuur 2026-0012", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "Jan Voorbeeld", "")},
		},
		{
			name:  "two named with their amount: not clear",
			tx:    banking.Transaction{AmountMinor: 12100, Description: "2026-0012 2026-0013", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "", ""), inv("b", "2026-0013", 12100, "", "")},
		},
		{
			name:  "two of the same account and amount: not clear",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyIBAN: iban, BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "", iban), inv("b", "2026-0013", 12100, "", iban)},
		},
		{
			name:  "account and amount, but the text names another: not clear",
			tx:    banking.Transaction{AmountMinor: 12100, CounterpartyIBAN: iban, Description: "2026-0013", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12100, "", iban), inv("b", "2026-0013", 5000, "", "")},
		},
		{
			name:  "partly matched already: none",
			tx:    banking.Transaction{AmountMinor: 12100, LinkedMinor: 100, Description: "2026-0012", BookingDate: day},
			cands: []banking.Candidate{inv("a", "2026-0012", 12000, "", "")},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := banking.Propose(c.tx, c.cands)
			if c.want == "" {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, c.want, got.ID)
		})
	}
}

func TestProposal_moneyOutPaysABill(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tx := banking.Transaction{AmountMinor: -25000, BookingDate: day, CounterpartyName: "Example Software BV", Description: "Invoice 2026-985941"}

	got := banking.Propose(tx, supplierBills(day))

	require.NotNil(t, got)
	assert.Equal(t, "named", got.ID)
	assert.Contains(t, got.Reasons, banking.ReasonNumber)
}

func TestPlanProposals(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cands := []banking.Candidate{{Kind: banking.TargetInvoice, ID: "inv", Number: "2026-0012", OpenMinor: 12100}}
	older := banking.Transaction{ID: "older", AmountMinor: 12100, Description: "2026-0012", BookingDate: day}
	newer := banking.Transaction{ID: "newer", AmountMinor: 12100, Description: "2026-0012", BookingDate: day.AddDate(0, 0, 1)}
	plain := banking.Transaction{ID: "plain", AmountMinor: 500, Description: "coffee", BookingDate: day}

	t.Run("one document is proposed once, for the earliest payment", func(t *testing.T) {
		add, drop := banking.PlanProposals([]banking.Transaction{newer, older, plain}, func(banking.Transaction) []banking.Candidate { return cands }, nil, false)
		require.Len(t, add, 1)
		assert.Equal(t, "older", add[0].TransactionID)
		assert.Equal(t, banking.TargetInvoice, add[0].Kind)
		assert.Equal(t, "inv", add[0].TargetID)
		assert.Equal(t, []banking.Reason{banking.ReasonNumber, banking.ReasonAmount}, add[0].Reasons)
		assert.Empty(t, drop)
	})

	t.Run("a rejected proposal is not made again", func(t *testing.T) {
		have := []banking.Proposal{{ID: "p1", TransactionID: "older", Kind: banking.TargetInvoice, TargetID: "inv", RejectedAt: &day}}
		add, drop := banking.PlanProposals([]banking.Transaction{older}, func(banking.Transaction) []banking.Candidate { return cands }, have, true)
		assert.Empty(t, add)
		assert.Empty(t, drop)
	})

	t.Run("an open proposal still standing is kept, a stale one dropped", func(t *testing.T) {
		have := []banking.Proposal{
			{ID: "keep", TransactionID: "older", Kind: banking.TargetInvoice, TargetID: "inv"},
			{ID: "stale", TransactionID: "plain", Kind: banking.TargetInvoice, TargetID: "gone"},
		}
		add, drop := banking.PlanProposals([]banking.Transaction{older, plain}, func(banking.Transaction) []banking.Candidate { return cands }, have, true)
		assert.Empty(t, add)
		assert.Equal(t, []string{"stale"}, drop)
	})

	t.Run("a document another transaction holds open is not proposed twice", func(t *testing.T) {
		have := []banking.Proposal{{ID: "held", TransactionID: "elsewhere", Kind: banking.TargetInvoice, TargetID: "inv"}}
		add, drop := banking.PlanProposals([]banking.Transaction{newer}, func(banking.Transaction) []banking.Candidate { return cands }, have, false)
		assert.Empty(t, add)
		assert.Empty(t, drop, "on new transactions only, a proposal of another transaction stays")
	})

	t.Run("looking at every open transaction drops the proposals of the others", func(t *testing.T) {
		have := []banking.Proposal{{ID: "held", TransactionID: "matched-since", Kind: banking.TargetInvoice, TargetID: "inv"}}
		add, drop := banking.PlanProposals([]banking.Transaction{newer}, func(banking.Transaction) []banking.Candidate { return cands }, have, true)
		assert.Equal(t, []string{"held"}, drop)
		require.Len(t, add, 1, "the document is free again")
		assert.Equal(t, "newer", add[0].TransactionID)
	})
}
