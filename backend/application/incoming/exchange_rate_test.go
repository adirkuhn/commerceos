package incoming_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/incoming"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

// datedRate is one rate from a date on.
type datedRate struct {
	from   time.Time
	micros int64
}

func (r *datedRate) RateOn(_ context.Context, base, currency string, date time.Time) (*fx.ExchangeRate, error) {
	if r == nil || date.Before(r.from) {
		return nil, nil
	}
	return &fx.ExchangeRate{BaseCurrency: base, CurrencyCode: currency, RateMicros: r.micros}, nil
}

func (d deps) fxSvc(t *testing.T, r *datedRate) *appincoming.Service {
	return appincoming.NewService(mockDB(t, 4), d.repo, codes(), stubShop{s: settingsDomain.TenantSettings{DefaultCurrency: "EUR"}}, d.files, d.outbox).
		WithClock(func() time.Time { return today }).WithRates(r)
}

func usdDoc(t *testing.T, d deps) *incoming.Document {
	t.Helper()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	in := filled()
	in.Currency = "USD"
	_, err = d.svc(t).Update(shopCtx(), doc.ID, in)
	require.NoError(t, err)
	return doc
}

func TestBook_FixesTheRateOfTheDocumentsDate(t *testing.T) {
	d := newDeps()
	doc := usdDoc(t, d)

	_, err := d.fxSvc(t, &datedRate{from: today, micros: 1_087_600}).Book(shopCtx(), doc.ID)
	assert.ErrorIs(t, err, fx.ErrExchangeRateNotFound, "no rate on or before the document's date (3 days ago)")

	got, err := d.fxSvc(t, &datedRate{from: today.AddDate(0, 0, -10), micros: 1_087_600}).Book(shopCtx(), doc.ID)
	require.NoError(t, err)
	require.NotNil(t, got.FXRateMicros)
	assert.Equal(t, int64(1_087_600), *got.FXRateMicros)
}

func TestSetExchangeRate_OnADraftOnly(t *testing.T) {
	d := newDeps()
	doc := usdDoc(t, d)
	typed := int64(1_100_000)

	got, err := d.fxSvc(t, nil).SetExchangeRate(shopCtx(), doc.ID, &typed)
	require.NoError(t, err)
	assert.Equal(t, int64(1_100_000), *got.FXRateMicros)

	got, err = d.fxSvc(t, nil).Book(shopCtx(), doc.ID)
	require.NoError(t, err, "the rate typed in needs no rate of the date")
	assert.Equal(t, int64(1_100_000), *got.FXRateMicros)

	_, err = d.fxSvc(t, nil).SetExchangeRate(shopCtx(), doc.ID, nil)
	assert.ErrorIs(t, err, incoming.ErrNotDraft)
	assert.Contains(t, d.outbox.Subjects(), "incoming.document.exchange_rate_set")
}
