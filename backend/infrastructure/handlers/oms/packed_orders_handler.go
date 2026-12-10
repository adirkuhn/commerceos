package oms

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type listPackedOrdersUC interface {
	Execute(ctx context.Context, day string, page, perPage int) (*appoms.ListPackedOrdersResult, error)
}

// WithPackedOrders wires the packing page's Packed tab.
func (h *Handler) WithPackedOrders(uc listPackedOrdersUC) *Handler {
	h.packedOrders = uc
	return h
}

func (h *Handler) ListPackedOrders(c *gin.Context, params genoms.ListPackedOrdersParams) {
	if h.packedOrders == nil {
		middleware.Fail(c, http.StatusNotFound, "NOT_FOUND", "not found")
		return
	}
	day, page, perPage := "", 1, 20
	if params.Day != nil {
		day = params.Day.Time.Format(time.DateOnly)
	}
	if params.Page != nil {
		page = *params.Page
	}
	if params.PerPage != nil {
		perPage = *params.PerPage
	}
	result, err := h.packedOrders.Execute(c.Request.Context(), day, page, perPage)
	if err := mapError(c, err); err != nil {
		return
	}
	packed := make([]omsDomain.SalesOrder, len(result.Orders))
	for i, o := range result.Orders {
		packed[i] = o.Order
	}
	orders, ok := h.genSalesOrders(c, packed...)
	if !ok {
		return
	}
	entries := make([]genoms.PackedOrder, len(result.Orders))
	for i, o := range result.Orders {
		entries[i] = genoms.PackedOrder{SalesOrder: orders[i], PackedAt: o.PackedAt, PackedBy: o.PackedBy, Label: toGenPackedLabel(o.Label)}
	}
	date, err := time.Parse(time.DateOnly, result.Day)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := genoms.PackedOrders{Entries: entries, Total: result.Total}
	resp.Day.Time = date
	c.JSON(http.StatusOK, genoms.PackedOrdersResponse{Data: &resp})
}

func toGenPackedLabel(l *appoms.PackedLabel) *genoms.PackedLabel {
	if l == nil {
		return nil
	}
	return &genoms.PackedLabel{ShipmentId: l.ShipmentID, Carrier: l.Carrier, Barcode: l.Barcode, TrackingUrl: l.TrackingURL}
}
