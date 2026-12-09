package posting_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/posting"
)

// ratesFake has one rate per currency from a date on.
type ratesFake struct {
	from  map[string]time.Time
	rates map[string]int64
}

func (r *ratesFake) set(currency string, from time.Time, micros int64) {
	if r.rates == nil {
		r.from, r.rates = map[string]time.Time{}, map[string]int64{}
	}
	r.from[currency], r.rates[currency] = from, micros
}

func (r *ratesFake) RateOn(_ context.Context, base, currency string, date time.Time) (*fx.ExchangeRate, error) {
	micros, ok := r.rates[currency]
	if !ok || date.Before(r.from[currency]) {
		return nil, nil
	}
	return &fx.ExchangeRate{BaseCurrency: base, CurrencyCode: currency, RateMicros: micros}, nil
}

func usdInvoice(id string, amount int64, rate *int64) *invoices.Invoice {
	inv := issued(id, amount)
	inv.Currency, inv.FXRateMicros = "USD", rate
	return inv
}

func lineOn(e *journal.Entry, account string) journal.Line {
	for _, l := range e.Lines {
		if l.AccountID == account {
			return l
		}
	}
	return journal.Line{}
}

func TestSync_foreignInvoicePostsAtItsFrozenRate(t *testing.T) {
	f := setUp(t)
	rate := int64(1_100_000)
	f.docs.invoices["inv-1"] = usdInvoice("inv-1", 10000, &rate)

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.Len(t, f.books.entries, 1)
	e := f.books.entries[0]
	assert.Equal(t, journal.Line{AccountID: "id-debtors", AmountMinor: 11000, CustomerID: ptr("cust"), ForeignCurrency: "USD", ForeignAmountMinor: 12100},
		journal.Line{AccountID: e.Lines[0].AccountID, AmountMinor: e.Lines[0].AmountMinor, CustomerID: e.Lines[0].CustomerID,
			ForeignCurrency: e.Lines[0].ForeignCurrency, ForeignAmountMinor: e.Lines[0].ForeignAmountMinor})
	assert.Equal(t, int64(-9091), lineOn(e, "id-sales").AmountMinor)
	assert.Equal(t, int64(-1909), lineOn(e, "id-vat_payable").AmountMinor)
}

func TestSync_foreignInvoiceIssuedBeforeRatesWereKeptTakesTheRateOfItsDate(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = usdInvoice("inv-1", 10000, nil)

	err := f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1")
	require.ErrorIs(t, err, posting.ErrExchangeRateMissing)

	f.rates.set("USD", day.AddDate(0, 0, -3), 1_100_000)
	_, err = f.svc.Retry(shopCtx(), f.index.problemIDs()[0])
	require.NoError(t, err)
	require.Len(t, f.books.entries, 1)
	assert.Equal(t, int64(11000), f.books.entries[0].Lines[0].AmountMinor)
}

func TestSync_foreignPaymentsBookTheExchangeDifferenceAndClearTheInvoice(t *testing.T) {
	f := setUp(t)
	rate := int64(1_100_000)
	inv := usdInvoice("inv-1", 10000, &rate)
	paid := day.AddDate(0, 1, 0)
	inv.Payments = []invoices.Payment{
		{ID: "p1", InvoiceID: "inv-1", PaidOn: paid, AmountMinor: 5000, CreatedAt: now},
		{ID: "p2", InvoiceID: "inv-1", PaidOn: paid.AddDate(0, 0, 1), AmountMinor: 7100, CreatedAt: now},
	}
	f.docs.invoices["inv-1"] = inv
	f.index.owners["p1"], f.index.owners["p2"] = "inv-1", "inv-1"
	f.rates.set("USD", paid, 1_000_000)

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.InvoicePayment, "p1"))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.InvoicePayment, "p2"))
	require.Len(t, f.books.entries, 3)

	var debtors, result int64
	for _, e := range f.books.entries {
		debtors += lineOn(e, "id-debtors").AmountMinor
		result += lineOn(e, "id-exchange_result").AmountMinor
	}
	assert.Zero(t, debtors, "paid in full: debtors are cleared to the cent")
	assert.Equal(t, int64(-1100), result, "121.00 USD booked at 110.00 EUR came in as 121.00 EUR: a gain of 11.00")
	assert.Equal(t, int64(5000), lineOn(f.books.entries[1], "id-suspense").AmountMinor)
	assert.Equal(t, int64(-4545), lineOn(f.books.entries[1], "id-debtors").AmountMinor)
}

func TestSync_foreignBankAccountClearsAtTheDocumentsRate(t *testing.T) {
	f := setUp(t)
	rate := int64(1_100_000)
	inv := usdInvoice("inv-1", 10000, &rate)
	paid := day.AddDate(0, 1, 0)
	inv.Payments = []invoices.Payment{{ID: "p1", InvoiceID: "inv-1", PaidOn: paid, AmountMinor: 12100, BankTransactionID: ptr("tx-1"), CreatedAt: now}}
	f.docs.invoices["inv-1"] = inv
	f.docs.accounts["acc-usd"] = &banking.Summary{Account: banking.Account{ID: "acc-usd", Currency: "USD", LedgerAccountID: ptr("id-bank")}}
	f.docs.txs["tx-1"] = &banking.Transaction{ID: "tx-1", AccountID: "acc-usd", BookingDate: paid, AmountMinor: 12100}
	f.docs.pays["tx-1"] = []banking.LinkedPayment{{Kind: banking.TargetInvoice, PaymentID: "p1", TargetID: "inv-1", AmountMinor: 12100}}
	f.rates.set("USD", paid, 1_210_000)

	require.NoError(t, f.svc.Sync(shopCtx(), posting.BankTransaction, "tx-1"))
	require.Len(t, f.books.entries, 1)
	e := f.books.entries[0]
	assert.Equal(t, int64(10000), lineOn(e, "id-bank").AmountMinor)
	assert.Equal(t, int64(-11000), lineOn(e, "id-debtors").AmountMinor)
	assert.Equal(t, int64(1000), lineOn(e, "id-exchange_result").AmountMinor, "a loss of 10.00")
	assert.Equal(t, int64(12100), lineOn(e, "id-bank").ForeignAmountMinor)
}

func (x *index) problemIDs() []string {
	var out []string
	for _, p := range x.problems {
		out = append(out, p.ID)
	}
	return out
}
