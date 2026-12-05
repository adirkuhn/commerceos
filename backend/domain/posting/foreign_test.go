package posting_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/posting"
)

// 1 EUR = 1.1 USD.
const usdRate = 1_100_000

var fxAcc = func() posting.Accounts { a := acc; a.ExchangeResult = "fx"; return a }()

type fgot struct {
	account  string
	amount   int64
	currency string
	foreign  int64
}

func fflat(p *posting.Plan) []fgot {
	var out []fgot
	for _, l := range p.Lines {
		out = append(out, fgot{l.AccountID, l.AmountMinor, l.ForeignCurrency, l.ForeignAmountMinor})
	}
	return out
}

func TestToShop_roundsHalfAwayFromZero(t *testing.T) {
	assert.Equal(t, int64(10000), posting.ToShop(11000, usdRate))
	assert.Equal(t, int64(9), posting.ToShop(10, usdRate), "9.09 rounds down")
	assert.Equal(t, int64(1), posting.ToShop(1, 2_000_000), "0.5 rounds up")
	assert.Equal(t, int64(-1), posting.ToShop(-1, 2_000_000), "-0.5 rounds away from zero")
	assert.Equal(t, int64(0), posting.ToShop(0, usdRate))
	assert.Equal(t, int64(900_000_000_000_000), posting.ToShop(900_000_000_000_000, 1_000_000), "no overflow")
}

func TestForInvoice_foreignConvertsEachLineAndTheReceivableTakesTheRounding(t *testing.T) {
	// two categories of 10.00 USD each (9.09 EUR each) and 21% VAT on 20.00 USD = 4.20 USD (3.82 EUR)
	p, err := posting.ForInvoice(posting.Invoice{Number: "2026-0001", IssueDate: day, Currency: "USD", RateMicros: usdRate,
		Lines: []posting.DocLine{
			{Amount: 1000, RateBasisPoints: 2100, VATCodeID: ptr("high")},
			{Amount: 1000, RateBasisPoints: 2100, VATCodeID: ptr("high"), LedgerAccountID: ptr("services")},
		}}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []fgot{
		{"deb", 2200, "USD", 2420},
		{"sales", -909, "USD", -1000},
		{"services", -909, "USD", -1000},
		{"vat-out", -382, "USD", -420},
	}, fflat(p))
	assert.Equal(t, int64(0), sum(p), "balances: 2200 = 909 + 909 + 382")
}

func TestForInvoice_foreignWithoutRateAndSameCurrency(t *testing.T) {
	_, err := posting.ForInvoice(posting.Invoice{Currency: "USD", IssueDate: day, Lines: []posting.DocLine{{Amount: 100}}}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrExchangeRateMissing)

	p, err := posting.ForInvoice(posting.Invoice{Number: "1", IssueDate: day, Currency: "eur", RateMicros: usdRate,
		Lines: []posting.DocLine{{Amount: 100}}}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []fgot{{"deb", 100, "", 0}, {"sales", -100, "", 0}}, fflat(p), "the shop's own currency keeps no foreign amount")
}

func TestForDocument_foreignPayableTakesTheRounding(t *testing.T) {
	p, err := posting.ForDocument(posting.Document{Reference: "F-1", Date: day, Currency: "USD", RateMicros: usdRate,
		SupplierID: ptr("sup"), Lines: []posting.DocLine{{Amount: 1000, RateBasisPoints: 2100, VATCodeID: ptr("high"), LedgerAccountID: ptr("costs")}}}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []fgot{{"costs", 909, "USD", 1000}, {"vat-in", 191, "USD", 210}, {"cred", -1100, "USD", -1210}}, fflat(p))
	assert.Equal(t, int64(0), sum(p))
}

func TestSettlement_clearsAtTheFrozenRateAndTheLastPaymentClearsTheRest(t *testing.T) {
	// booked 2200 EUR for 2420 USD; ToShop(2420) would be 2200 too, so book 2201 to see the rest go
	s := posting.Settlement{RateMicros: usdRate, Gross: 2420, Booked: 2201}
	assert.Equal(t, int64(909), s.Cleared(1000))
	s.Before = 1000
	assert.Equal(t, int64(2201-909), s.Cleared(1420), "the payment that settles it clears what is left exactly")
	s.Before = 2420
	assert.Equal(t, int64(2109-2201), s.Cleared(-100), "a refund after it is settled")
}

func TestForInvoicePayment_foreignBooksTheDifferenceOnExchangeResult(t *testing.T) {
	// invoiced at 1.10, paid at 1.00: 10.00 USD is now 10.00 EUR, booked at 9.09
	p, err := posting.ForInvoicePayment(posting.Payment{PaidOn: day, Amount: 1000, Currency: "USD", RateMicros: 1_000_000,
		Settlement: &posting.Settlement{RateMicros: usdRate, Gross: 2420, Booked: 2200}, PartyID: ptr("cust")}, "EUR", fxAcc)
	require.NoError(t, err)
	assert.Equal(t, []fgot{{"susp", 1000, "USD", 1000}, {"deb", -909, "USD", -1000}, {"fx", -91, "", 0}}, fflat(p), "a gain")
	assert.Equal(t, int64(0), sum(p))

	out, err := posting.ForIncomingPayment(posting.Payment{PaidOn: day, Amount: 1210, Currency: "USD", RateMicros: 1_000_000,
		Settlement: &posting.Settlement{RateMicros: usdRate, Gross: 1210, Booked: 1100}, PartyID: ptr("sup")}, "EUR", fxAcc)
	require.NoError(t, err)
	assert.Equal(t, []fgot{{"cred", 1100, "USD", 1210}, {"susp", -1210, "USD", -1210}, {"fx", 110, "", 0}}, fflat(out), "a loss")
	assert.Equal(t, int64(0), sum(out))
}

func TestForInvoicePayment_foreignNeedsRatesAndTheExchangeAccount(t *testing.T) {
	_, err := posting.ForInvoicePayment(posting.Payment{PaidOn: day, Amount: 1000, Currency: "USD"}, "EUR", fxAcc)
	assert.ErrorIs(t, err, posting.ErrExchangeRateMissing)

	_, err = posting.ForInvoicePayment(posting.Payment{PaidOn: day, Amount: 1000, Currency: "USD", RateMicros: 1_000_000,
		Settlement: &posting.Settlement{RateMicros: usdRate, Gross: 2420, Booked: 2200}}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrRoleMissing, "a difference needs the exchange result account")

	p, err := posting.ForInvoicePayment(posting.Payment{PaidOn: day, Amount: 1000, Currency: "USD", RateMicros: usdRate,
		Settlement: &posting.Settlement{RateMicros: usdRate, Gross: 2420, Booked: 2200}}, "EUR", acc)
	require.NoError(t, err, "no difference: no exchange result account needed")
	assert.Len(t, p.Lines, 2)
}

func TestForTransaction_foreignAccount(t *testing.T) {
	// a USD account: 15.00 USD in at 1.00, 10.00 USD of it pays an invoice booked at 1.10, 5.00 USD on a category
	p, err := posting.ForTransaction(posting.Transaction{BookingDate: day, Amount: 1500, Currency: "USD", RateMicros: 1_000_000,
		LedgerAccountID: ptr("bank-usd"), Links: []posting.Link{
			{Kind: posting.LinkInvoice, Amount: 1000, PartyID: ptr("cust"), Settlement: &posting.Settlement{RateMicros: usdRate, Gross: 2420, Booked: 2200}},
			{Kind: posting.LinkCategory, Amount: 300, LedgerAccountID: "interest"},
		}}, "EUR", fxAcc)
	require.NoError(t, err)
	assert.Equal(t, []fgot{
		{"bank-usd", 1500, "USD", 1500},
		{"deb", -909, "USD", -1000},
		{"fx", -91, "", 0},
		{"interest", -300, "USD", -300},
		{"susp", -200, "USD", -200},
	}, fflat(p))
	assert.Equal(t, int64(0), sum(p))

	out, err := posting.ForTransaction(posting.Transaction{BookingDate: day, Amount: -1210, Currency: "USD", RateMicros: 1_000_000,
		LedgerAccountID: ptr("bank-usd"), Links: []posting.Link{
			{Kind: posting.LinkIncoming, Amount: -1210, PartyID: ptr("sup"), Settlement: &posting.Settlement{RateMicros: usdRate, Gross: 1210, Booked: 1100}},
		}}, "EUR", fxAcc)
	require.NoError(t, err)
	assert.Equal(t, []fgot{{"bank-usd", -1210, "USD", -1210}, {"cred", 1100, "USD", 1210}, {"fx", 110, "", 0}}, fflat(out))

	_, err = posting.ForTransaction(posting.Transaction{BookingDate: day, Amount: 1, Currency: "GBP", LedgerAccountID: ptr("b")}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrExchangeRateMissing)
}

func TestSameLines_comparesTheForeignAmount(t *testing.T) {
	a := []journal.Line{{AccountID: "x", AmountMinor: 1, ForeignCurrency: "USD", ForeignAmountMinor: 2}}
	b := []journal.Line{{AccountID: "x", AmountMinor: 1, ForeignCurrency: "USD", ForeignAmountMinor: 3}}
	assert.False(t, journal.SameLines(a, b))
	assert.True(t, journal.SameLines(a, a))
}
