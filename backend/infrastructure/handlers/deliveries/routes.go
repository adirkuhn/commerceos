package deliveries

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type routingUC interface {
	Status(ctx context.Context) (*appdeliveries.RoutingStatus, error)
	SetKey(ctx context.Context, apiKey string) error
	RemoveKey(ctx context.Context) error
}

type routesUC interface {
	Plan(ctx context.Context, date time.Time, courierID string) (*deliveriesDomain.Route, error)
	UseDistances(ctx context.Context, date time.Time, courierID string) (*appdeliveries.DistancesResult, error)
}

func (h *Handler) GetDeliveryRouting(c *gin.Context) {
	status, err := h.uc.Routing.Status(c.Request.Context())
	if mapError(c, err) != nil {
		return
	}
	out := gendeliveries.DeliveryRouting{Connected: status.Connected}
	if status.Start != nil {
		out.Start = &status.Start.Label
	}
	c.JSON(http.StatusOK, gendeliveries.DeliveryRoutingResponse{Data: out})
}

func (h *Handler) SetDeliveryRoutingKey(c *gin.Context) {
	var req gendeliveries.SetDeliveryRoutingKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if mapError(c, h.uc.Routing.SetKey(c.Request.Context(), req.ApiKey)) != nil {
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) RemoveDeliveryRoutingKey(c *gin.Context) {
	if mapError(c, h.uc.Routing.RemoveKey(c.Request.Context())) != nil {
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) PlanDeliveryRoute(c *gin.Context, date openapi_types.Date) {
	var req gendeliveries.PlanDeliveryRouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	courierID := ""
	if req.CourierId != nil {
		courierID = req.CourierId.String()
	}
	route, err := h.uc.Routes.Plan(c.Request.Context(), date.Time, courierID)
	if mapError(c, err) != nil {
		return
	}
	out, err := toGenRoute(route)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.DeliveryRouteResponse{Data: out})
}

func (h *Handler) UseDeliveryRouteDistances(c *gin.Context, date openapi_types.Date) {
	var req gendeliveries.UseDeliveryRouteDistancesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	res, err := h.uc.Routes.UseDistances(c.Request.Context(), date.Time, req.CourierId.String())
	if mapError(c, err) != nil {
		return
	}
	route, err := toGenRoute(res.Route)
	if mapError(c, err) != nil {
		return
	}
	filled, err := toUUIDs(res.Filled)
	if mapError(c, err) != nil {
		return
	}
	kept, err := toUUIDs(res.Kept)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.DeliveryRouteDistancesResponse{Data: gendeliveries.DeliveryRouteDistances{
		Route: route, Filled: filled, Kept: kept,
	}})
}

func toGenRoute(r *deliveriesDomain.Route) (gendeliveries.DeliveryRoute, error) {
	out := gendeliveries.DeliveryRoute{
		Date:     openapi_types.Date{Time: r.Date},
		ReturnKm: float64(r.ReturnMeters) / 1000,
		TotalKm:  float64(r.TotalMeters()) / 1000,
	}
	if r.CourierID != "" {
		id, err := uuid.Parse(r.CourierID)
		if err != nil {
			return out, err
		}
		out.CourierId = &id
	}
	var err error
	if out.Stops, err = toGenRouteStops(r.Stops); err != nil {
		return out, err
	}
	out.NotPlaced, err = toGenRouteStops(r.NotPlaced)
	return out, err
}

func toGenRouteStops(stops []deliveriesDomain.RouteStop) ([]gendeliveries.DeliveryRouteStop, error) {
	out := make([]gendeliveries.DeliveryRouteStop, 0, len(stops))
	for _, s := range stops {
		id, err := uuid.Parse(s.SalesOrderID)
		if err != nil {
			return nil, err
		}
		out = append(out, gendeliveries.DeliveryRouteStop{SalesOrderId: id, OrderNumber: s.Number, LegKm: kmOf(s.LegMeters)})
	}
	return out, nil
}

func toUUIDs(ids []string) ([]openapi_types.UUID, error) {
	out := make([]openapi_types.UUID, 0, len(ids))
	for _, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}
