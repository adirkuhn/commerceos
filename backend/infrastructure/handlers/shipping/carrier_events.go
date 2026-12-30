package shipping

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genshipping "github.com/adirkuhn/commerceos/api/shipping"
	"github.com/adirkuhn/commerceos/domain/tracking"
)

type readCarrierEventsUseCase interface {
	Execute(ctx context.Context, shipmentID string) ([]tracking.Event, error)
}

// WithCarrierEvents serves a shipment's history as its carrier tells it
// (#407).
func (h *Handler) WithCarrierEvents(uc readCarrierEventsUseCase) *Handler {
	h.carrierEvents = uc
	return h
}

func (h *Handler) ListShipmentCarrierEvents(c *gin.Context, shipmentId openapi_types.UUID) {
	out := []genshipping.CarrierEvent{}
	if h.carrierEvents == nil {
		c.JSON(http.StatusOK, gin.H{"data": out, "error": nil})
		return
	}
	events, err := h.carrierEvents.Execute(c.Request.Context(), shipmentId.String())
	if err != nil {
		mapErr(c, err)
		return
	}
	for _, e := range events {
		out = append(out, genshipping.CarrierEvent{Code: e.Code, Status: e.Status, Description: e.Description, Place: e.Place, OccurredAt: e.At})
	}
	c.JSON(http.StatusOK, gin.H{"data": out, "error": nil})
}

// pickupPointResponse is where the parcel waits (#407); nil when unknown.
func pickupPointResponse(p *tracking.Address) *genshipping.PickupPoint {
	if p == nil {
		return nil
	}
	return &genshipping.PickupPoint{
		Name: p.Name, Street: p.Street, Number: p.Number, NumberSuffix: p.NumberSuffix,
		PostalCode: p.PostalCode, City: p.City, Country: p.Country, AddressLine: p.Line(), MapUrl: p.MapURL(),
	}
}
