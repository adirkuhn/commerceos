package posting_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/posting"
)

func i64(n int64) *int64 { return &n }

// charged is an invoice line copied from an order: its net and VAT as
// charged, its amount the net (prices without VAT).
func charged(net, vat int64, code string) posting.DocLine {
	return posting.DocLine{Amount: net, RateBasisPoints: 900, VATCodeID: ptr(code), Net: i64(net), VAT: i64(vat)}
}

// The journal entry of an invoice copied from an order books the amounts
// as charged: debtors the order total, VAT the sum of the lines' VAT,
// revenue the sum of their net -- no VAT worked out again (issue #116).
func TestForInvoice_copiedLinesBookTheirAmountsAsCharged(t *testing.T) {
	lines := []posting.DocLine{
		charged(1008, 91, "low"), charged(825, 74, "low"), charged(732, 66, "low"), charged(824, 74, "low"),
		charged(913, 82, "low"), charged(450, 40, "low"), charged(412, 37, "low"), charged(732, 66, "low"),
		charged(458, 41, "low"), charged(733, 66, "low"),
	}
	p, err := posting.ForInvoice(posting.Invoice{Number: "2026-0100", IssueDate: day, Currency: "EUR", CustomerID: ptr("cust"), Lines: lines}, "EUR", acc)

	require.NoError(t, err)
	assert.Equal(t, []got{
		{"deb", 7724, "", "c:cust"},
		{"sales", -7087, "low", ""},
		{"vat-out", -637, "low", ""},
	}, flat(p), "6.37 VAT, not 70.87 x 9% = 6.38")

	for i := range lines {
		lines[i].Amount = *lines[i].Net + *lines[i].VAT
	}
	incl, err := posting.ForInvoice(posting.Invoice{Number: "2026-0100", IssueDate: day, Currency: "EUR", CustomerID: ptr("cust"),
		PricesIncludeTax: true, Lines: lines}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, flat(p), flat(incl), "however the prices are shown")
}

func TestForInvoice_copiedAndTypedLinesAtOneRate(t *testing.T) {
	p, err := posting.ForInvoice(posting.Invoice{Number: "2026-0101", IssueDate: day, Currency: "EUR",
		Lines: []posting.DocLine{
			charged(450, 40, "low"),
			{Amount: 333, RateBasisPoints: 900, VATCodeID: ptr("low"), LedgerAccountID: ptr("other")},
			{Amount: 333, RateBasisPoints: 900, VATCodeID: ptr("low"), LedgerAccountID: ptr("other")},
		}}, "EUR", acc)

	require.NoError(t, err)
	assert.Equal(t, int64(0), sum(p))
	// Typed: 6.66 at 9% is 0.5994 -> 0.60 for the rate; copied 0.40 as is.
	assert.Equal(t, []got{
		{"deb", 450 + 40 + 666 + 60, "", ""},
		{"sales", -450, "low", ""},
		{"other", -666, "low", ""},
		{"vat-out", -100, "low", ""},
	}, flat(p))
}

func TestForInvoice_creditNoteOfCopiedLinesIsTheNegative(t *testing.T) {
	p, err := posting.ForInvoice(posting.Invoice{Number: "2026-0102", IssueDate: day, Currency: "EUR",
		Lines: []posting.DocLine{charged(-913, -82, "low"), charged(-450, -40, "low")}}, "EUR", acc)

	require.NoError(t, err)
	assert.Equal(t, []got{{"deb", -1485, "", ""}, {"sales", 1363, "low", ""}, {"vat-out", 122, "low", ""}}, flat(p))
}
