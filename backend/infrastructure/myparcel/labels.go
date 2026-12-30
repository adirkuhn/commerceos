package myparcel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	"github.com/adirkuhn/commerceos/domain/tracking"
)

type LabelResult struct {
	Data        []byte
	ContentType string
}

type TrackTraceResult struct {
	StatusCode  int
	StatusMain  string
	TrackingURL string
	// DeliveryWindow is when the carrier expects to deliver (#387); nil
	// when MyParcel has none or sent one that does not parse.
	DeliveryWindow *deliverywindow.Window
	// CarrierEventCode is the carrier's code for the current event (#406).
	CarrierEventCode string
	// CarrierEvents is the carrier's events, the current one first, then
	// the history newest first (#407).
	CarrierEvents []tracking.Event
	// Location is the place the carrier names for the current event; at a
	// pickup point, the pickup point (#407). Nil when none.
	Location *tracking.Address
}

// GetLabel fetches a shipment's label. format is "pdf" or "zpl" -- see
// domain/shipping.LabelFormatPDF/LabelFormatZPL -- the response Content-Type
// (Accept header), fixed at shipment-creation time. size is the physical
// page format for this fetch (domain/shipping.LabelSizeA4/LabelSizeA6),
// sent as the `format` query param -- see the package doc comment's third
// flagged item; unconfirmed against a real sandbox response. Empty size
// omits the query param, leaving MyParcel's own default.
func (c *Client) GetLabel(ctx context.Context, myParcelShipmentID int64, format, size string) (LabelResult, error) {
	accept := "application/pdf"
	if format == "zpl" {
		accept = "application/vnd.shipment_label+zpl"
	}

	url := c.cfg.BaseURL + "/shipment_labels/" + strconv.FormatInt(myParcelShipmentID, 10)
	if size != "" {
		url += "?format=" + size
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return LabelResult{}, fmt.Errorf("myparcel: build label request: %w", err)
	}
	req.Header.Set(authHeader, c.authValue())
	req.Header.Set("Accept", accept)

	resp, err := c.http.Do(req)
	if err != nil {
		return LabelResult{}, fmt.Errorf("myparcel: label request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return LabelResult{}, &APIError{StatusCode: resp.StatusCode, Body: string(body)}
	}
	return LabelResult{Data: body, ContentType: resp.Header.Get("Content-Type")}, nil
}

type trackTraceEnvelope struct {
	Data struct {
		TrackTraces []struct {
			Status struct {
				Current int    `json:"current"`
				Main    string `json:"main"`
			} `json:"status"`
			// LinkConsumerPortal is the carrier-specific tracking page
			// (e.g. PostNL's own tracktrace URL) MyParcel's docs say is
			// meant to be shared with the end customer -- confirmed against
			// developer.myparcel.nl/api-reference/06.shipments.html's own
			// example response.
			LinkConsumerPortal string `json:"link_consumer_portal"`
			// DeliveryMoment and DeliveryMomentType come only with
			// ?extra_info=delivery_moment (#387). Raw: the shape is not
			// trusted, a malformed one must not fail the status.
			DeliveryMoment     json.RawMessage `json:"delivery_moment"`
			DeliveryMomentType *string         `json:"delivery_moment_type"`
			// Code is the carrier's own code for the current event (#406):
			// a string in every answer seen, raw so a number or an odd
			// shape never fails the status.
			Code json.RawMessage `json:"code"`
			// The current event's description, time and place, and the
			// earlier events (#407). Raw: an odd shape is left out.
			Description *string         `json:"description"`
			Time        *string         `json:"time"`
			Location    json.RawMessage `json:"location"`
			History     json.RawMessage `json:"history"`
		} `json:"tracktraces"`
	} `json:"data"`
}

// GetTrackTrace fetches a shipment's current tracking status, with the
// expected delivery time when MyParcel has one (#387). See the package doc
// comment and domain/shipping.Shipment.IsTerminal for the status caveats.
// When the call asking for the delivery time fails, the status is fetched
// again without it: the status (and the message it sends) never waits on
// the time.
func (c *Client) GetTrackTrace(ctx context.Context, myParcelShipmentID int64) (TrackTraceResult, error) {
	path := "/tracktraces/" + strconv.FormatInt(myParcelShipmentID, 10)
	result, err := c.getTrackTrace(ctx, path+deliveryMomentQuery)
	if err == nil {
		return result, nil
	}
	log.Printf("myparcel: tracktrace %d with delivery moment failed, fetching without: %v", myParcelShipmentID, err)
	return c.getTrackTrace(ctx, path)
}

func (c *Client) getTrackTrace(ctx context.Context, path string) (TrackTraceResult, error) {
	var resp trackTraceEnvelope
	if err := c.doJSON(ctx, http.MethodGet, path, "application/json", nil, &resp); err != nil {
		return TrackTraceResult{}, err
	}
	if len(resp.Data.TrackTraces) == 0 {
		return TrackTraceResult{}, fmt.Errorf("myparcel: get tracktrace: empty response")
	}
	tt := resp.Data.TrackTraces[0]
	kind := ""
	if tt.DeliveryMomentType != nil {
		kind = *tt.DeliveryMomentType
	}
	return TrackTraceResult{
		StatusCode: tt.Status.Current, StatusMain: tt.Status.Main, TrackingURL: tt.LinkConsumerPortal,
		DeliveryWindow: parseDeliveryWindow(tt.DeliveryMoment, kind), CarrierEventCode: parseEventCode(tt.Code),
		CarrierEvents: parseCarrierEvents(rawEvent{Code: tt.Code, Description: tt.Description, Time: tt.Time, Location: tt.Location}, tt.Status.Current, tt.History),
		Location:      parseLocation(tt.Location),
	}, nil
}
