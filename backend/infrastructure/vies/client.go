// Package vies checks EU VAT numbers with the European Commission's VIES
// REST API. A check sends only the number: nothing about the shop.
package vies

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/adirkuhn/commerceos/domain/lookups"
)

// DefaultBaseURL is the VIES REST API.
const DefaultBaseURL = "https://ec.europa.eu/taxation_customs/vies/rest-api"

const maxResponse = 1 << 20

// Client calls the VIES REST API.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New is a client for the real VIES.
func New() *Client {
	return &Client{BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

var _ lookups.VIES = (*Client)(nil)

type answer struct {
	IsValid       bool   `json:"isValid"`
	UserError     string `json:"userError"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	ErrorWrappers []struct {
		Error string `json:"error"`
	} `json:"errorWrappers"`
}

func unavailable(why string) error {
	return fmt.Errorf("%w: %s", lookups.ErrVIESUnavailable, why)
}

// Check asks VIES about v. A member state that cannot answer, VIES being
// busy or down, all come back as lookups.ErrVIESUnavailable.
func (c *Client) Check(ctx context.Context, v lookups.VATNumber) (lookups.VIESAnswer, error) {
	u := c.BaseURL + "/ms/" + url.PathEscape(v.Country) + "/vat/" + url.PathEscape(v.Local)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return lookups.VIESAnswer{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "CommerceOS")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return lookups.VIESAnswer{}, unavailable("request failed")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return lookups.VIESAnswer{}, unavailable("reading the answer failed")
	}
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		return lookups.VIESAnswer{}, unavailable(fmt.Sprintf("status %d, no answer", resp.StatusCode))
	}
	code := a.UserError
	if code == "" && len(a.ErrorWrappers) > 0 {
		code = a.ErrorWrappers[0].Error
	}
	switch {
	case code == "INVALID_INPUT":
		return lookups.VIESAnswer{}, lookups.ErrVATNumberInvalid
	case resp.StatusCode != http.StatusOK:
		return lookups.VIESAnswer{}, unavailable(fmt.Sprintf("status %d %s", resp.StatusCode, code))
	case code == "VALID", code == "INVALID", code == "" && a.IsValid:
		return lookups.VIESAnswer{Valid: a.IsValid, Name: a.Name, Address: a.Address}, nil
	default:
		return lookups.VIESAnswer{}, unavailable(code)
	}
}
