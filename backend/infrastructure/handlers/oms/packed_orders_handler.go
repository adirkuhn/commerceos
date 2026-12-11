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
	Execute(ctx context.Context, in appoms.ListPackedOrdersInput) (*appoms.ListPackedOrdersResult, error)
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
	in := appoms.ListPackedOrdersInput{Page: 1, PerPage: 20, View: omsDomain.QueueViewAll}
	if params.From != nil {
		in.From = params.From.Time.Format(time.DateOnly)
	}
	if params.To != nil {
		in.To = params.To.Time.Format(time.DateOnly)
	}
	if params.View != nil {
		view, err := omsDomain.ParseQueueView(string(*params.View))
		if err := mapError(c, err); err != nil {
			return
		}
		in.View = view
	}
	if params.Q != nil {
		in.Search = *params.Q
	}
	if params.Page != nil {
		in.Page = *params.Page
	}
	if params.PerPage != nil {
		in.PerPage = *params.PerPage
	}
	result, err := h.packedOrders.Execute(c.Request.Context(), in)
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
		if err := entries[i].PackingSessionId.UnmarshalText([]byte(o.SessionID)); err != nil {
			mapError(c, err)
			return
		}
	}
	from, err := time.Parse(time.DateOnly, result.From)
	if err := mapError(c, err); err != nil {
		return
	}
	to, err := time.Parse(time.DateOnly, result.To)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := genoms.PackedOrders{Entries: entries, Total: result.Total}
	resp.From.Time, resp.To.Time = from, to
	c.JSON(http.StatusOK, genoms.PackedOrdersResponse{Data: &resp})
}

func toGenPackedLabel(l *appoms.PackedLabel) *genoms.PackedLabel {
	if l == nil {
		return nil
	}
	return &genoms.PackedLabel{ShipmentId: l.ShipmentID, Carrier: l.Carrier, Barcode: l.Barcode, TrackingUrl: l.TrackingURL}
}
