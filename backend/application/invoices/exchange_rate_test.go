package invoices_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// fixedRates knows one rate per currency, on every date.
type fixedRates map[string]int64

func (r fixedRates) RateOn(_ context.Context, base, currency string, _ time.Time) (*fx.ExchangeRate, error) {
	micros, ok := r[currency]
	if !ok {
		return nil, nil
	}
	return &fx.ExchangeRate{BaseCurrency: base, CurrencyCode: currency, RateMicros: micros}, nil
}

func (d deps) fxService(t *testing.T, r fixedRates) *appinvoices.Service {
	return appinvoices.NewService(manyTx(t), d.repo, d.customers, d.orders, dutchCodes(), dutchShop(), d.outbox).
		WithClock(func() time.Time { return today }).WithRates(r)
}

func usdDraft(t *testing.T, d deps, svc *appinvoices.Service) invoices.Invoice {
	t.Helper()
	inv, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Currency: "USD", Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	return *inv
}

func TestIssue_FixesTheExchangeRateOfTheIssueDate(t *testing.T) {
	d := newDeps()
	svc := d.fxService(t, fixedRates{"USD": 1_087_600})
	inv := usdDraft(t, d, svc)
	assert.Nil(t, inv.FXRateMicros, "a draft follows the rate of its issue date")

	got, err := svc.Issue(shopCtx(), inv.ID)

	require.NoError(t, err)
	require.NotNil(t, got.FXRateMicros)
	assert.Equal(t, int64(1_087_600), *got.FXRateMicros)
}

func TestIssue_WithoutARateTakesNoNumber(t *testing.T) {
	d := newDeps()
	svc := d.fxService(t, fixedRates{})
	inv := usdDraft(t, d, svc)

	_, err := svc.Issue(shopCtx(), inv.ID)

	assert.ErrorIs(t, err, fx.ErrExchangeRateNotFound)
	assert.Zero(t, d.repo.counter[standard(2026)], "the number series has no gap")
}

func TestIssue_KeepsTheRateTypedInAndNoneInTheShopsCurrency(t *testing.T) {
	d := newDeps()
	svc := d.fxService(t, fixedRates{"USD": 1_087_600})
	inv := usdDraft(t, d, svc)
	typed := int64(1_100_000)
	_, err := svc.SetExchangeRate(shopCtx(), inv.ID, &typed)
	require.NoError(t, err)

	got, err := svc.Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(1_100_000), *got.FXRateMicros)
	_, err = svc.SetExchangeRate(shopCtx(), inv.ID, nil)
	assert.ErrorIs(t, err, invoices.ErrNotDraft, "fixed once issued")

	eurDraft, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	eur := *eurDraft
	_, err = svc.SetExchangeRate(shopCtx(), eur.ID, &typed)
	require.NoError(t, err)
	got, err = svc.Issue(shopCtx(), eur.ID)
	require.NoError(t, err)
	assert.Nil(t, got.FXRateMicros, "the shop's own currency keeps no rate")
	assert.Contains(t, d.outbox.Subjects(), "invoices.invoice.exchange_rate_set")
}

func TestSetExchangeRate_RefusesANonPositiveRate(t *testing.T) {
	d := newDeps()
	svc := d.fxService(t, nil)
	inv := usdDraft(t, d, svc)
	zero := int64(0)
	_, err := svc.SetExchangeRate(shopCtx(), inv.ID, &zero)
	assert.ErrorIs(t, err, fx.ErrInvalidRate)
}

func TestRecordExternal_KeepsTheRateItWasBookedAt(t *testing.T) {
	d := newDeps()
	svc := d.fxService(t, fixedRates{}) // no rate of its own for the date
	in := externalInput()
	in.Draft.Currency = "USD"
	rate := int64(1_086_957)
	in.FXRateMicros = &rate
	inv, err := svc.RecordExternal(shopCtx(), in, nil)
	require.NoError(t, err)
	require.NotNil(t, inv.FXRateMicros)
	assert.Equal(t, rate, *inv.FXRateMicros)

	bad := int64(0)
	in.Number, in.FXRateMicros = "OLD-18", &bad
	_, err = svc.RecordExternal(shopCtx(), in, nil)
	assert.ErrorIs(t, err, fx.ErrInvalidRate)
}
