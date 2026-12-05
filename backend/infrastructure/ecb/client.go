// Package ecb reads the European Central Bank's euro foreign exchange
// reference rates, published as XML on working days around 16:00 CET. It
// sends nothing about the shop: it only downloads the public files.
package ecb

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/fx"
)

// DefaultBaseURL is where the ECB publishes the reference rates.
const DefaultBaseURL = "https://www.ecb.europa.eu/stats/eurofxref"

const maxResponse = 4 << 20

var (
	ErrUnavailable = fx.ErrECBUnavailable
	ErrInvalidFeed = fx.ErrECBInvalidFeed
)

// Client downloads the reference rates.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New is a client for the real ECB.
func New() *Client {
	return &Client{BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

var _ fx.ECBFeed = (*Client)(nil)

// Latest is the most recent day published.
func (c *Client) Latest(ctx context.Context) (fx.ECBDay, error) {
	days, err := c.get(ctx, "/eurofxref-daily.xml")
	if err != nil {
		return fx.ECBDay{}, err
	}
	return days[len(days)-1], nil
}

// Last90Days is every day published in the last 90 days, oldest first.
func (c *Client) Last90Days(ctx context.Context) ([]fx.ECBDay, error) {
	return c.get(ctx, "/eurofxref-hist-90d.xml")
}

func (c *Client) get(ctx context.Context, path string) ([]fx.ECBDay, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/xml")
	req.Header.Set("User-Agent", "CommerceOS")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	return Parse(io.LimitReader(resp.Body, maxResponse))
}

type envelope struct {
	Days []struct {
		Time  string `xml:"time,attr"`
		Rates []struct {
			Currency string `xml:"currency,attr"`
			Rate     string `xml:"rate,attr"`
		} `xml:"Cube"`
	} `xml:"Cube>Cube"`
}

// Parse reads an ECB reference-rate file (the daily one or a history),
// oldest day first. Anything that does not read as rates is ErrInvalidFeed.
func Parse(r io.Reader) ([]fx.ECBDay, error) {
	var env envelope
	if err := xml.NewDecoder(r).Decode(&env); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidFeed, err)
	}
	if len(env.Days) == 0 {
		return nil, fmt.Errorf("%w: no days", ErrInvalidFeed)
	}
	days := make([]fx.ECBDay, 0, len(env.Days))
	for _, d := range env.Days {
		date, err := time.Parse("2006-01-02", d.Time)
		if err != nil {
			return nil, fmt.Errorf("%w: date %q", ErrInvalidFeed, d.Time)
		}
		if len(d.Rates) == 0 {
			return nil, fmt.Errorf("%w: %s has no rates", ErrInvalidFeed, d.Time)
		}
		perEUR := make(map[string]int64, len(d.Rates))
		for _, rate := range d.Rates {
			if !fx.ValidCurrencyCode(rate.Currency) {
				return nil, fmt.Errorf("%w: currency %q", ErrInvalidFeed, rate.Currency)
			}
			micros, err := fx.ParseRateMicros(rate.Rate)
			if err != nil {
				return nil, fmt.Errorf("%w: %s rate %q", ErrInvalidFeed, rate.Currency, rate.Rate)
			}
			perEUR[rate.Currency] = micros
		}
		days = append(days, fx.ECBDay{Date: date, PerEUR: perEUR})
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Date.Before(days[j].Date) })
	return days, nil
}
