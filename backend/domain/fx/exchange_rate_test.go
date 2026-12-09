package fx_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/fx"
)

func TestExchangeRate_Convert(t *testing.T) {
	t.Run("applies the rate and rounds half away from zero", func(t *testing.T) {
		rate := fx.ExchangeRate{RateMicros: 1_087_600} // 1.0876
		require.Equal(t, int64(1088), rate.Convert(1000))
		require.Equal(t, int64(10876), rate.Convert(10000))
	})

	t.Run("keeps the fifth and sixth decimal", func(t *testing.T) {
		rate := fx.ExchangeRate{RateMicros: 853_905} // 0.853905
		require.Equal(t, int64(853_905), rate.Convert(1_000_000))
	})

	t.Run("zero stays zero", func(t *testing.T) {
		rate := fx.ExchangeRate{RateMicros: 1_087_600}
		require.Equal(t, int64(0), rate.Convert(0))
	})

	t.Run("negative amounts convert symmetrically (refunds)", func(t *testing.T) {
		rate := fx.ExchangeRate{RateMicros: 1_087_600}
		require.Equal(t, -rate.Convert(1000), rate.Convert(-1000))
	})

	t.Run("parity is a no-op", func(t *testing.T) {
		rate := fx.ExchangeRate{RateMicros: fx.Parity}
		require.Equal(t, int64(4599), rate.Convert(4599))
	})
}

func TestValidCurrencyCode(t *testing.T) {
	cases := []struct {
		code string
		want bool
	}{
		{"EUR", true},
		{"USD", true},
		{"eur", false},
		{"EU", false},
		{"EURO", false},
		{"", false},
		{"12R", false},
	}
	for _, c := range cases {
		require.Equal(t, c.want, fx.ValidCurrencyCode(c.code), c.code)
	}
}

func TestParseRateMicros(t *testing.T) {
	ok := map[string]int64{
		"1.0876":   1_087_600,
		"162.53":   162_530_000,
		"0.85390":  853_900,
		"1":        1_000_000,
		"17523.03": 17_523_030_000,
		"0.000001": 1,
		" 4.5 ":    4_500_000,
	}
	for in, want := range ok {
		got, err := fx.ParseRateMicros(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "0", "0.0000001", "-1.2", "1,08", "abc", "1.2.3", ".5", "1.", "99999999999"} {
		_, err := fx.ParseRateMicros(bad)
		require.ErrorIs(t, err, fx.ErrInvalidRate, bad)
	}
}

func TestFormatRateMicros(t *testing.T) {
	require.Equal(t, "1.0876", fx.FormatRateMicros(1_087_600))
	require.Equal(t, "162.53", fx.FormatRateMicros(162_530_000))
	require.Equal(t, "1", fx.FormatRateMicros(1_000_000))
	require.Equal(t, "0.000001", fx.FormatRateMicros(1))
}

func TestNewManualRate(t *testing.T) {
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

	r, err := fx.NewManualRate("EUR", "USD", day, 1_087_600)
	require.NoError(t, err)
	require.Equal(t, fx.SourceManual, r.Source)
	require.Equal(t, "EUR", r.BaseCurrency)
	require.Equal(t, day, r.RateDate)

	_, err = fx.NewManualRate("EUR", "usd", day, 1_087_600)
	require.ErrorIs(t, err, fx.ErrInvalidCurrencyCode)
	_, err = fx.NewManualRate("EUR", "USD", day, 0)
	require.ErrorIs(t, err, fx.ErrInvalidRate)
	_, err = fx.NewManualRate("EUR", "EUR", day, 1_000_000)
	require.ErrorIs(t, err, fx.ErrBaseCurrency)
	_, err = fx.NewManualRate("EUR", "USD", time.Time{}, 1_087_600)
	require.ErrorIs(t, err, fx.ErrInvalidDate)
}

func TestCrossRates(t *testing.T) {
	ecb := map[string]int64{"USD": 1_087_600, "GBP": 853_900, "JPY": 162_530_000}

	t.Run("a euro shop takes the ECB rates as they are", func(t *testing.T) {
		got, err := fx.CrossRates(ecb, "EUR")
		require.NoError(t, err)
		require.Equal(t, ecb, got)
	})

	t.Run("another base goes through the euro", func(t *testing.T) {
		got, err := fx.CrossRates(ecb, "USD")
		require.NoError(t, err)
		require.NotContains(t, got, "USD")
		require.Equal(t, int64(919_456), got["EUR"]) // 1 / 1.0876
		require.Equal(t, int64(785_123), got["GBP"]) // 0.8539 / 1.0876
		require.Equal(t, int64(149_439_132), got["JPY"])
	})

	t.Run("a base the ECB does not publish", func(t *testing.T) {
		_, err := fx.CrossRates(ecb, "XAF")
		require.ErrorIs(t, err, fx.ErrBaseNotPublished)
	})
}

func TestLatestECBDay(t *testing.T) {
	at := func(s string) time.Time {
		tm, err := time.Parse(time.RFC3339, s)
		require.NoError(t, err)
		return tm
	}
	d := func(s string) time.Time { tm, _ := time.Parse("2006-01-02", s); return tm }
	// Thursday before and after 16:00 in Frankfurt (UTC+1 in December).
	require.Equal(t, d("2026-12-02"), fx.LatestECBDay(at("2026-12-03T14:59:00Z")))
	require.Equal(t, d("2026-12-03"), fx.LatestECBDay(at("2026-12-03T15:00:00Z")))
	// Monday morning: Friday's.
	require.Equal(t, d("2026-12-04"), fx.LatestECBDay(at("2026-12-07T08:00:00Z")))
	// Weekend: Friday's.
	require.Equal(t, d("2026-12-04"), fx.LatestECBDay(at("2026-12-06T20:00:00Z")))
	require.Equal(t, d("2026-12-04"), fx.ECBTodayOrBefore(at("2026-12-06T20:00:00Z")))
	require.Equal(t, d("2026-12-03"), fx.ECBTodayOrBefore(at("2026-12-03T08:00:00Z")))

	require.Equal(t, 0, fx.WorkingDaysAfter(d("2026-12-04"), d("2026-12-06")))
	require.Equal(t, 1, fx.WorkingDaysAfter(d("2026-12-04"), d("2026-12-07")))
	require.Equal(t, 3, fx.WorkingDaysAfter(d("2026-11-27"), d("2026-12-02")))
}
