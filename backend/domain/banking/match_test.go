package banking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
)

func str(s string) *string { return &s }

func TestState(t *testing.T) {
	assert.Equal(t, banking.Unmatched, banking.State(1000, 0))
	assert.Equal(t, banking.Partly, banking.State(1000, 400))
	assert.Equal(t, banking.Matched, banking.State(1000, 1000))
	assert.Equal(t, banking.Partly, banking.State(-1000, -1))
	assert.Equal(t, banking.Matched, banking.State(-1000, -1000))
}

func TestCheckLink(t *testing.T) {
	assert.NoError(t, banking.CheckLink(1000, 0, 1000))
	assert.NoError(t, banking.CheckLink(1000, 600, 400))
	assert.NoError(t, banking.CheckLink(-1000, -600, -400))
	assert.ErrorIs(t, banking.CheckLink(1000, 0, 0), banking.ErrLinkZero)
	assert.ErrorIs(t, banking.CheckLink(1000, 0, -10), banking.ErrLinkSign)
	assert.ErrorIs(t, banking.CheckLink(-1000, 0, 10), banking.ErrLinkSign)
	assert.ErrorIs(t, banking.CheckLink(1000, 600, 401), banking.ErrLinkTooMuch)
	assert.ErrorIs(t, banking.CheckLink(-1000, -1000, -1), banking.ErrLinkTooMuch)
}

func TestNewAllocation(t *testing.T) {
	tx := banking.Transaction{ID: "tx", TenantID: "t", AccountID: "acc", AmountMinor: -5000}

	a, err := banking.NewAllocation(tx, -1000, banking.AllocationInput{AmountMinor: -4000, LedgerAccountID: str("cost"), Note: " fees "}, banking.ViaManual, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(-4000), a.AmountMinor)
	assert.Equal(t, "fees", a.Note)
	assert.Equal(t, banking.ViaManual, a.Via)

	_, err = banking.NewAllocation(tx, 0, banking.AllocationInput{AmountMinor: -1000}, banking.ViaManual, nil)
	assert.ErrorIs(t, err, banking.ErrAllocationTarget)
	_, err = banking.NewAllocation(tx, 0, banking.AllocationInput{AmountMinor: -1000, LedgerAccountID: str("a"), CounterAccountID: str("b")}, banking.ViaManual, nil)
	assert.ErrorIs(t, err, banking.ErrAllocationTarget)
	_, err = banking.NewAllocation(tx, 0, banking.AllocationInput{AmountMinor: -1000, CounterAccountID: str("acc")}, banking.ViaManual, nil)
	assert.ErrorIs(t, err, banking.ErrTransferSameAccount)
	_, err = banking.NewAllocation(tx, -4500, banking.AllocationInput{AmountMinor: -1000, LedgerAccountID: str("c")}, banking.ViaManual, nil)
	assert.ErrorIs(t, err, banking.ErrLinkTooMuch)
	_, err = banking.NewAllocation(tx, 0, banking.AllocationInput{AmountMinor: -1000, LedgerAccountID: str("c")}, banking.ViaRule, nil)
	assert.ErrorIs(t, err, banking.ErrRuleRequired)
}

func TestFindRFs(t *testing.T) {
	// RF18 5390 0754 7034 is the ISO 11649 example.
	got := banking.FindRFs("Betaling rf18 5390 0754 7034 dank je")
	assert.Contains(t, got, "RF18539007547034")
	assert.Contains(t, banking.FindRFs("RF3120260001"), "RF3120260001")
	assert.Empty(t, banking.FindRFs("RF99 no reference here"))
	assert.Empty(t, banking.FindRFs(""))
}

func rule(in banking.RuleInput) banking.Rule {
	r, err := banking.NewRule("t", in, time.Now())
	if err != nil {
		panic(err)
	}
	return *r
}

func TestRule_Validation(t *testing.T) {
	_, err := banking.NewRule("t", banking.RuleInput{Name: "x", LedgerAccountID: str("c")}, time.Now())
	assert.ErrorIs(t, err, banking.ErrRuleNoCondition)
	_, err = banking.NewRule("t", banking.RuleInput{Name: " ", DescriptionContains: "a", LedgerAccountID: str("c")}, time.Now())
	assert.ErrorIs(t, err, banking.ErrRuleName)
	_, err = banking.NewRule("t", banking.RuleInput{Name: "x", DescriptionContains: "a"}, time.Now())
	assert.ErrorIs(t, err, banking.ErrRuleTarget)
	_, err = banking.NewRule("t", banking.RuleInput{Name: "x", DescriptionContains: "a", LedgerAccountID: str("c"), Direction: "sideways"}, time.Now())
	assert.ErrorIs(t, err, banking.ErrRuleDirection)
	lo, hi := int64(500), int64(100)
	_, err = banking.NewRule("t", banking.RuleInput{Name: "x", MinAmountMinor: &lo, MaxAmountMinor: &hi, LedgerAccountID: str("c")}, time.Now())
	assert.ErrorIs(t, err, banking.ErrRuleAmounts)
	_, err = banking.NewRule("t", banking.RuleInput{Name: "x", CounterpartyIBAN: "NL00XXXX", LedgerAccountID: str("c")}, time.Now())
	assert.ErrorIs(t, err, banking.ErrInvalidIBAN)
}

func TestRule_Matches(t *testing.T) {
	lo, hi := int64(1000), int64(5000)
	r := rule(banking.RuleInput{
		Name: "Hosting", Direction: "out", CounterpartyContains: "example cloud", DescriptionContains: "invoice",
		MinAmountMinor: &lo, MaxAmountMinor: &hi, LedgerAccountID: str("c"), Active: true,
	})
	tx := banking.Transaction{AmountMinor: -2000, CounterpartyName: "Example Cloud Ltd", Description: "Invoice 2026-17"}
	assert.True(t, r.Matches(tx))

	in := tx
	in.AmountMinor = 2000
	assert.False(t, r.Matches(in), "direction")
	big := tx
	big.AmountMinor = -6000
	assert.False(t, r.Matches(big), "amount range")
	other := tx
	other.CounterpartyName = "Someone else"
	assert.False(t, r.Matches(other), "counterparty")
	off := r
	off.Active = false
	assert.False(t, off.Matches(tx), "inactive")

	byIBAN := rule(banking.RuleInput{Name: "Rent", CounterpartyIBAN: "NL91 ABNA 0417 1643 00", LedgerAccountID: str("c"), Active: true})
	assert.True(t, byIBAN.Matches(banking.Transaction{AmountMinor: -1, CounterpartyIBAN: "NL91ABNA0417164300"}))
	assert.False(t, byIBAN.Matches(banking.Transaction{AmountMinor: -1}))
}

func TestFirstRule(t *testing.T) {
	a := rule(banking.RuleInput{Name: "a", DescriptionContains: "x", LedgerAccountID: str("c"), Active: true})
	b := rule(banking.RuleInput{Name: "b", DescriptionContains: "x", LedgerAccountID: str("d"), Active: true})
	a.Position, b.Position = 2, 1
	got := banking.FirstRule([]banking.Rule{a, b}, banking.Transaction{AmountMinor: 1, Description: "x"})
	require.NotNil(t, got)
	assert.Equal(t, "b", got.Name)
	assert.Nil(t, banking.FirstRule([]banking.Rule{a}, banking.Transaction{AmountMinor: 1, Description: "y"}))
}

var day = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)

func TestAutoMatch(t *testing.T) {
	inv := banking.Candidate{Kind: banking.TargetInvoice, ID: "inv-1", Number: "2026-0001", RF: "RF3120260001", OpenMinor: 12100}
	other := banking.Candidate{Kind: banking.TargetInvoice, ID: "inv-2", Number: "2026-0002", RF: "RF0420260002", OpenMinor: 12100}
	tx := banking.Transaction{AmountMinor: 12100, Description: "Payment RF31 2026 0001"}

	got := banking.AutoMatch(tx, []banking.Candidate{other, inv})
	require.NotNil(t, got)
	assert.Equal(t, "inv-1", got.ID)

	short := tx
	short.AmountMinor = 12000
	assert.Nil(t, banking.AutoMatch(short, []banking.Candidate{inv}), "amount must be the open balance")
	out := tx
	out.AmountMinor = -12100
	assert.Nil(t, banking.AutoMatch(out, []banking.Candidate{inv}), "money going out is not an invoice payment")
	none := tx
	none.Description = "Payment 2026-0001"
	assert.Nil(t, banking.AutoMatch(none, []banking.Candidate{inv}), "only the RF reference links by itself")
	doc := inv
	doc.Kind = banking.TargetIncoming
	assert.Nil(t, banking.AutoMatch(tx, []banking.Candidate{doc}), "only sales invoices")
}

func TestSuggest_RanksAndExplains(t *testing.T) {
	due := day.AddDate(0, 0, -2)
	byRF := banking.Candidate{Kind: banking.TargetInvoice, ID: "a", Number: "2026-0001", RF: "RF3120260001", OpenMinor: 5000, DueDate: &due}
	byIBAN := banking.Candidate{Kind: banking.TargetInvoice, ID: "b", Number: "2026-0007", OpenMinor: 12100, PartyName: "Jan Voorbeeld", PartyIBAN: "NL91ABNA0417164300", DueDate: &due}
	unrelated := banking.Candidate{Kind: banking.TargetInvoice, ID: "c", Number: "2026-0009", OpenMinor: 999, PartyName: "Beispiel GmbH"}
	tx := banking.Transaction{BookingDate: day, AmountMinor: 12100, CounterpartyName: "J. Voorbeeld", CounterpartyIBAN: "NL91ABNA0417164300", Description: "thanks"}

	got := banking.Suggest(tx, []banking.Candidate{unrelated, byRF, byIBAN}, 5)

	require.Len(t, got, 1)
	assert.Equal(t, "b", got[0].ID)
	assert.ElementsMatch(t, []banking.Reason{banking.ReasonAmount, banking.ReasonIBAN, banking.ReasonName, banking.ReasonDate}, got[0].Reasons)

	tx.Description = "RF31 2026 0001 and 2026-0007"
	got = banking.Suggest(tx, []banking.Candidate{unrelated, byRF, byIBAN}, 5)
	require.Len(t, got, 2)
	assert.Equal(t, "b", got[0].ID, "number, amount and IBAN outweigh the RF alone")
	assert.Contains(t, got[0].Reasons, banking.ReasonNumber)
	assert.Equal(t, "a", got[1].ID)
	assert.Contains(t, got[1].Reasons, banking.ReasonRF)
}

func TestSuggest_IncomingByReference(t *testing.T) {
	doc := banking.Candidate{Kind: banking.TargetIncoming, ID: "d", Number: "", Reference: "INV-55821", OpenMinor: 3000, PartyName: "Example Cloud Ltd"}
	tx := banking.Transaction{BookingDate: day, AmountMinor: -3000, CounterpartyName: "EXAMPLE CLOUD", Description: "inv 55821"}

	got := banking.Suggest(tx, []banking.Candidate{doc}, 5)

	require.Len(t, got, 1)
	assert.Contains(t, got[0].Reasons, banking.ReasonNumber)
	assert.Contains(t, got[0].Reasons, banking.ReasonAmount)
	assert.Contains(t, got[0].Reasons, banking.ReasonName)
}

func TestSuggest_Limit(t *testing.T) {
	var cands []banking.Candidate
	for i := 0; i < 8; i++ {
		cands = append(cands, banking.Candidate{Kind: banking.TargetInvoice, ID: string(rune('a' + i)), OpenMinor: 100})
	}
	got := banking.Suggest(banking.Transaction{AmountMinor: 100, BookingDate: day}, cands, 3)
	assert.Len(t, got, 0, "an equal amount alone is not enough")
}

func TestSameParty(t *testing.T) {
	assert.True(t, banking.SameParty("Example Cloud Ltd", "EXAMPLE CLOUD"))
	assert.True(t, banking.SameParty("Jan Voorbeeld", "J. Voorbeeld"))
	assert.False(t, banking.SameParty("Example Shop B.V.", "Beispiel GmbH"))
	assert.False(t, banking.SameParty("B.V.", "B.V."), "legal forms alone are no name")
	assert.False(t, banking.SameParty("", "x"))
}

func TestSuggest_Refunds(t *testing.T) {
	refundDue := banking.Candidate{Kind: banking.TargetInvoice, ID: "r", Number: "2026-0042", OpenMinor: 2500, Refund: true, PartyName: "Jan Voorbeeld"}
	owed := banking.Candidate{Kind: banking.TargetInvoice, ID: "o", Number: "2026-0043", OpenMinor: 2500, PartyName: "Jan Voorbeeld"}
	supplierRefund := banking.Candidate{Kind: banking.TargetIncoming, ID: "s", Reference: "CN-7781", OpenMinor: 1200, Refund: true, PartyName: "Beispiel GmbH"}

	out := banking.Transaction{BookingDate: day, AmountMinor: -2500, CounterpartyName: "J Voorbeeld", Description: "refund 2026-0042"}
	got := banking.Suggest(out, []banking.Candidate{refundDue, owed, supplierRefund}, 5)
	require.Len(t, got, 1, "money out refunds a sales invoice, never pays one")
	assert.Equal(t, "r", got[0].ID)

	in := banking.Transaction{BookingDate: day, AmountMinor: 1200, CounterpartyName: "Beispiel GmbH", Description: "credit CN-7781"}
	got = banking.Suggest(in, []banking.Candidate{refundDue, owed, supplierRefund}, 5)
	require.Len(t, got, 1, "money in from a supplier is its refund")
	assert.Equal(t, "s", got[0].ID)
}

func TestSuggest_PaymentBatchItem(t *testing.T) {
	when := day.AddDate(0, 0, -1)
	inBatch := banking.Candidate{Kind: banking.TargetIncoming, ID: "d", Reference: "X1", OpenMinor: 4000, PartyIBAN: "NL20INGB0001234567",
		Batch: &banking.CandidateBatch{BatchID: "b1", ItemAmount: 4000, ExecutionDate: when}}
	tx := banking.Transaction{BookingDate: day, AmountMinor: -4000, CounterpartyIBAN: "NL20INGB0001234567"}

	got := banking.Suggest(tx, []banking.Candidate{inBatch}, 5)

	require.Len(t, got, 1)
	assert.Equal(t, banking.ReasonBatch, got[0].Reasons[0], "the batch is the strongest reason")
	assert.Contains(t, got[0].Reasons, banking.ReasonIBAN)
}

func TestAutoMatch_NeverARefund(t *testing.T) {
	c := banking.Candidate{Kind: banking.TargetInvoice, ID: "a", RF: "RF3120260001", OpenMinor: 5000, Refund: true}
	assert.Nil(t, banking.AutoMatch(banking.Transaction{AmountMinor: 5000, Description: "RF31 2026 0001"}, []banking.Candidate{c}))
}

func TestSuggest_BestWhenPaidOnTheIssueDate(t *testing.T) {
	issued := day
	for _, term := range []int{14, 30, 60} {
		due := day.AddDate(0, 0, term)
		inv := banking.Candidate{Kind: banking.TargetInvoice, ID: "a", Number: "2026-0001", OpenMinor: 12100,
			PartyName: "Example Buyer BV", DueDate: &due, Date: &issued}
		tx := banking.Transaction{BookingDate: day, AmountMinor: 12100, CounterpartyName: "EXAMPLE BUYER", Description: "thanks"}

		got := banking.Suggest(tx, []banking.Candidate{inv}, 5)
		require.Len(t, got, 1, "term %d days", term)
		assert.True(t, got[0].Best, "term %d days", term)

		other := inv
		other.ID, other.Number = "b", "2026-0002"
		got = banking.Suggest(tx, []banking.Candidate{inv, other}, 5)
		require.Len(t, got, 2)
		assert.False(t, got[0].Best || got[1].Best, "two alike: neither is proposed")
	}
}
