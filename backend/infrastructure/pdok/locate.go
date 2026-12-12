package pdok

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

var _ deliveriesDomain.Geocoder = (*Client)(nil)

type pointSearchResponse struct {
	Response struct {
		Docs []struct {
			Postcode    string `json:"postcode"`
			Huisnummer  int    `json:"huisnummer"`
			CentroideLL string `json:"centroide_ll"`
		} `json:"docs"`
	} `json:"response"`
}

// Locate puts a Dutch address on the map: the centre of the building at
// its postcode and house number (the suffix does not matter for a drive).
// Any other country, or a building the register doesn't have, is
// ErrPlaceNotFound.
func (c *Client) Locate(ctx context.Context, p deliveriesDomain.Place) (deliveriesDomain.Point, error) {
	country := strings.ToUpper(strings.TrimSpace(p.Country))
	postcode := normalizePostcode(p.Postcode)
	number := deliveriesDomain.HouseNumber(p.Address1, p.Address2)
	if (country != "" && country != "NL") || postcode == "" || number == "" {
		return deliveriesDomain.Point{}, deliveriesDomain.ErrPlaceNotFound
	}
	q := url.Values{}
	q.Set("q", postcode+" "+number)
	q.Set("fq", "type:adres")
	q.Set("fl", "postcode,huisnummer,centroide_ll")
	q.Set("rows", "1")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"?"+q.Encode(), nil)
	if err != nil {
		return deliveriesDomain.Point{}, fmt.Errorf("pdok: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return deliveriesDomain.Point{}, fmt.Errorf("pdok: request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return deliveriesDomain.Point{}, fmt.Errorf("pdok: request failed (%d)", resp.StatusCode)
	}
	var body pointSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return deliveriesDomain.Point{}, fmt.Errorf("pdok: decode response: %w", err)
	}
	if len(body.Response.Docs) == 0 {
		return deliveriesDomain.Point{}, deliveriesDomain.ErrPlaceNotFound
	}
	doc := body.Response.Docs[0]
	if normalizePostcode(doc.Postcode) != postcode || strconv.Itoa(doc.Huisnummer) != number {
		return deliveriesDomain.Point{}, deliveriesDomain.ErrPlaceNotFound
	}
	point, ok := parsePoint(doc.CentroideLL)
	if !ok {
		return deliveriesDomain.Point{}, deliveriesDomain.ErrPlaceNotFound
	}
	return point, nil
}

// parsePoint reads PDOK's "POINT(lon lat)".
func parsePoint(s string) (deliveriesDomain.Point, bool) {
	inner, ok := strings.CutPrefix(strings.TrimSpace(s), "POINT(")
	if !ok {
		return deliveriesDomain.Point{}, false
	}
	parts := strings.Fields(strings.TrimSuffix(inner, ")"))
	if len(parts) != 2 {
		return deliveriesDomain.Point{}, false
	}
	lon, errLon := strconv.ParseFloat(parts[0], 64)
	lat, errLat := strconv.ParseFloat(parts[1], 64)
	if errLon != nil || errLat != nil {
		return deliveriesDomain.Point{}, false
	}
	return deliveriesDomain.Point{Lon: lon, Lat: lat}, true
}
