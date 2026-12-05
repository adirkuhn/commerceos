// Package fx holds the shop's exchange rates: one rate per currency per
// day, against the shop's own currency (its base). A rate is typed in by
// hand or, when the shop switches it on, taken from the European Central
// Bank's daily reference rates. On a day with both, the hand-typed one
// counts. Pricing in a channel that runs in another currency and, later,
// documents in another currency read the rate that applies on a date: the
// latest one on or before it.
package fx

import (
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrExchangeRateNotFound: no rate on or before the date asked for.
	ErrExchangeRateNotFound = errs.New("EXCHANGE_RATE_NOT_FOUND", "no exchange rate on or before this date")
	ErrInvalidCurrencyCode  = errs.New("EXCHANGE_RATE_INVALID_CURRENCY", "currency code must be 3 uppercase letters")
	ErrInvalidRate          = errs.New("EXCHANGE_RATE_INVALID", "exchange rate must be a positive number with at most 6 decimals")
	ErrInvalidDate          = errs.New("EXCHANGE_RATE_INVALID_DATE", "exchange rate needs a date")
	ErrBaseCurrency         = errs.New("EXCHANGE_RATE_BASE_CURRENCY", "the shop's own currency needs no exchange rate")
	// ErrBaseNotPublished: the ECB has no rate for the shop's currency, so
	// its rates cannot be turned into rates against it.
	ErrBaseNotPublished = errs.New("EXCHANGE_RATE_BASE_NOT_PUBLISHED", "the ECB publishes no rate for the shop's currency")
)

// Source is where a rate came from.
type Source string

const (
	SourceManual Source = "manual"
	SourceECB    Source = "ecb"
)

// Parity is a rate of exactly 1, in millionths.
const Parity int64 = 1_000_000

// maxRateMicros keeps amount × rate inside int64 for any amount up to
// about 9 × 10^8 minor units.
const maxRateMicros int64 = 10_000_000_000_000

// ExchangeRate says that on RateDate, 1 unit of BaseCurrency (the shop's
// currency when the rate was saved) was worth RateMicros/1 000 000 units
// of CurrencyCode -- e.g. EUR→USD at 1.0876 is 1 087 600.
type ExchangeRate struct {
	ID           string
	TenantID     string
	RateDate     time.Time // a calendar date, UTC midnight
	BaseCurrency string
	CurrencyCode string
	RateMicros   int64
	Source       Source
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ValidCurrencyCode reports whether code is 3 uppercase ASCII letters
// (e.g. "EUR", "USD") -- shared by every domain that takes a currency code
// as user input, so the format check lives in exactly one place.
func ValidCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// Day is t's calendar date as UTC midnight, the form DATE columns use.
func Day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// NewManualRate is a rate typed in by hand.
func NewManualRate(base, currency string, date time.Time, rateMicros int64) (ExchangeRate, error) {
	if !ValidCurrencyCode(currency) {
		return ExchangeRate{}, ErrInvalidCurrencyCode
	}
	if currency == base {
		return ExchangeRate{}, ErrBaseCurrency
	}
	if rateMicros <= 0 || rateMicros > maxRateMicros {
		return ExchangeRate{}, ErrInvalidRate
	}
	if date.IsZero() {
		return ExchangeRate{}, ErrInvalidDate
	}
	return ExchangeRate{RateDate: Day(date), BaseCurrency: base, CurrencyCode: currency, RateMicros: rateMicros, Source: SourceManual}, nil
}

// Convert applies this rate to a minor-units amount in the base currency,
// rounding half away from zero.
func (r ExchangeRate) Convert(baseMinorUnits int64) int64 {
	if baseMinorUnits == 0 {
		return 0
	}
	negative := baseMinorUnits < 0
	if negative {
		baseMinorUnits = -baseMinorUnits
	}
	converted := (baseMinorUnits*r.RateMicros + Parity/2) / Parity
	if negative {
		return -converted
	}
	return converted
}

// ParseRateMicros reads a decimal rate such as "1.0876" (a point, at most
// 6 decimals, more than zero) as millionths, without floating point.
func ParseRateMicros(s string) (int64, error) {
	s = strings.TrimSpace(s)
	whole, frac, hasPoint := strings.Cut(s, ".")
	if whole == "" || (hasPoint && frac == "") || len(frac) > 6 || len(whole) > 7 {
		return 0, ErrInvalidRate
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, ErrInvalidRate
			}
		}
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, ErrInvalidRate
	}
	frac += strings.Repeat("0", 6-len(frac))
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, ErrInvalidRate
	}
	micros := w*Parity + f
	if micros <= 0 || micros > maxRateMicros {
		return 0, ErrInvalidRate
	}
	return micros, nil
}

// FormatRateMicros writes millionths as a decimal without trailing zeros.
func FormatRateMicros(micros int64) string {
	s := strconv.FormatInt(micros/Parity, 10)
	frac := strings.TrimRight(strconv.FormatInt(micros%Parity+Parity, 10)[1:], "0")
	if frac == "" {
		return s
	}
	return s + "." + frac
}

// CrossRates turns rates against the euro (as the ECB publishes them)
// into rates against base. For a euro shop they are the same; otherwise
// each currency goes through the euro, the euro itself is added and base
// is left out. Rounded half up to millionths.
func CrossRates(perEUR map[string]int64, base string) (map[string]int64, error) {
	if base == "EUR" {
		out := make(map[string]int64, len(perEUR))
		for c, r := range perEUR {
			out[c] = r
		}
		return out, nil
	}
	b, ok := perEUR[base]
	if !ok || b <= 0 {
		return nil, ErrBaseNotPublished
	}
	out := make(map[string]int64, len(perEUR))
	out["EUR"] = divRound(Parity*Parity, b)
	for c, r := range perEUR {
		if c == base {
			continue
		}
		out[c] = divRound(r*Parity, b)
	}
	return out, nil
}

func divRound(a, b int64) int64 { return (a + b/2) / b }

var (
	// ErrECBUnavailable: the ECB could not be reached or answered with an error.
	ErrECBUnavailable = errs.New("ECB_UNAVAILABLE", "the ECB rates could not be fetched")
	// ErrECBInvalidFeed: the ECB answered with something that is not its rates.
	ErrECBInvalidFeed = errs.New("ECB_INVALID_FEED", "the ECB answer is not a list of rates")
)

var (
	ErrForbidden = errs.New("EXCHANGE_RATE_FORBIDDEN", "only an owner or admin can change the exchange-rate settings")
	ErrECBOff    = errs.New("ECB_RATES_OFF", "switch the ECB rates on first")
)

// ecbZone is where the ECB publishes, around 16:00 on working days.
var ecbZone = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Berlin"); err == nil {
		return loc
	}
	return time.FixedZone("CET", 3600)
}()

// ecbPublishHour: the day's rates are out by then.
const ecbPublishHour = 16

// LatestECBDay is the newest day whose ECB rates are out at now: today
// from 16:00 Frankfurt time on a working day, otherwise the working day
// before. Bank holidays are not known: on one, the day simply never comes.
func LatestECBDay(now time.Time) time.Time {
	local := now.In(ecbZone)
	d := Day(local)
	if local.Hour() < ecbPublishHour || !workingDay(d) {
		d = d.AddDate(0, 0, -1)
	}
	for !workingDay(d) {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// ECBTodayOrBefore is today in Frankfurt, or the working day before on a
// weekend: the newest day a fetch asked for now could bring.
func ECBTodayOrBefore(now time.Time) time.Time {
	d := Day(now.In(ecbZone))
	for !workingDay(d) {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// WorkingDaysAfter counts the working days after from, up to and with to.
func WorkingDaysAfter(from, to time.Time) int {
	n := 0
	for d := Day(from).AddDate(0, 0, 1); !d.After(Day(to)); d = d.AddDate(0, 0, 1) {
		if workingDay(d) {
			n++
		}
	}
	return n
}

func workingDay(d time.Time) bool {
	return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
}
