// Package openrouteservice plans delivery routes with OpenRouteService
// (https://openrouteservice.org), with the shop's own API key: the
// optimization endpoint (VROOM) orders the stops within their time
// ranges, the directions endpoint gives the driving distance of each leg.
package openrouteservice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

const (
	// HeiGIT moved OpenRouteService to api.heigit.org; the old
	// api.openrouteservice.org answers 410 Gone since 2026-11-24.
	defaultBaseURL = "https://api.heigit.org"
	// optimizationPath is the VROOM route optimization endpoint.
	optimizationPath = "/vroom/v0"
	directionsPath   = "/openrouteservice/v2/directions/"
	profile          = "driving-car"
	// maxWaypoints is the most points one directions request takes on the
	// standard plan; longer drives are asked in parts.
	maxWaypoints = 50
)

// Config's BaseURL defaults to OpenRouteService's own API when empty;
// overridable so tests can point at an httptest.Server.
type Config struct {
	BaseURL    string
	HTTPClient *http.Client
}

type Client struct {
	base string
	http *http.Client
}

var _ deliveriesDomain.RoutePlanner = (*Client)(nil)

func NewClient(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{base: cfg.BaseURL, http: cfg.HTTPClient}
}

type optimizationJob struct {
	ID          int        `json:"id"`
	Location    [2]float64 `json:"location"`
	TimeWindows [][2]int   `json:"time_windows,omitempty"`
}

type optimizationVehicle struct {
	ID      int        `json:"id"`
	Profile string     `json:"profile"`
	Start   [2]float64 `json:"start"`
	End     [2]float64 `json:"end"`
}

type optimizationRequest struct {
	Jobs     []optimizationJob     `json:"jobs"`
	Vehicles []optimizationVehicle `json:"vehicles"`
}

type optimizationResponse struct {
	Code   int `json:"code"`
	Routes []struct {
		Steps []struct {
			Type string `json:"type"`
			Job  int    `json:"job"`
			ID   int    `json:"id"`
		} `json:"steps"`
	} `json:"routes"`
}

// Order asks the optimization endpoint for one vehicle leaving start and
// coming back, visiting each job in its time range (seconds after
// midnight). Jobs it can't fit are left out of the order.
func (c *Client) Order(ctx context.Context, key string, start deliveriesDomain.Point, jobs []deliveriesDomain.RouteJob) ([]int, error) {
	req := optimizationRequest{Vehicles: []optimizationVehicle{{ID: 1, Profile: profile, Start: lonLat(start), End: lonLat(start)}}}
	for i, j := range jobs {
		job := optimizationJob{ID: i + 1, Location: lonLat(j.Point)}
		if j.HasWindow {
			job.TimeWindows = [][2]int{{j.WindowFrom, j.WindowTo}}
		}
		req.Jobs = append(req.Jobs, job)
	}
	var res optimizationResponse
	if err := c.post(ctx, key, optimizationPath, req, &res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("%w: optimization code %d", deliveriesDomain.ErrRoutingUnavailable, res.Code)
	}
	if len(res.Routes) == 0 {
		return []int{}, nil // no job could be fitted
	}
	var order []int
	for _, s := range res.Routes[0].Steps {
		if s.Type != "job" {
			continue
		}
		id := s.ID
		if id == 0 {
			id = s.Job
		}
		order = append(order, id-1)
	}
	return order, nil
}

type directionsRequest struct {
	Coordinates [][2]float64 `json:"coordinates"`
	Geometry    bool         `json:"geometry"`
}

type directionsResponse struct {
	Routes []struct {
		Segments []struct {
			Distance float64 `json:"distance"`
		} `json:"segments"`
	} `json:"routes"`
}

// Legs asks the directions endpoint for the drive through points, in parts
// of at most maxWaypoints, and gives each leg's distance in meters.
func (c *Client) Legs(ctx context.Context, key string, points []deliveriesDomain.Point) ([]int, error) {
	var legs []int
	for from := 0; from < len(points)-1; from += maxWaypoints - 1 {
		to := min(from+maxWaypoints, len(points))
		req := directionsRequest{}
		for _, p := range points[from:to] {
			req.Coordinates = append(req.Coordinates, lonLat(p))
		}
		var res directionsResponse
		if err := c.post(ctx, key, directionsPath+profile, req, &res); err != nil {
			return nil, err
		}
		if len(res.Routes) == 0 || len(res.Routes[0].Segments) != to-from-1 {
			return nil, fmt.Errorf("%w: directions gave no legs", deliveriesDomain.ErrRoutingUnavailable)
		}
		for _, s := range res.Routes[0].Segments {
			legs = append(legs, int(s.Distance+0.5))
		}
	}
	return legs, nil
}

func (c *Client) post(ctx context.Context, key, path string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("openrouteservice: encode: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("openrouteservice: build request: %w", err)
	}
	req.Header.Set("Authorization", key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", deliveriesDomain.ErrRoutingUnavailable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return deliveriesDomain.ErrRoutingKeyInvalid
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%w: %s %d: %s", deliveriesDomain.ErrRoutingUnavailable, path, resp.StatusCode, bytes.TrimSpace(text))
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("%w: decode %s: %w", deliveriesDomain.ErrRoutingUnavailable, path, err)
	}
	return nil
}

func lonLat(p deliveriesDomain.Point) [2]float64 { return [2]float64{p.Lon, p.Lat} }
