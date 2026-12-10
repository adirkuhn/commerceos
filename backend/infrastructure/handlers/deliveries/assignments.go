package deliveries

import (
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type appSkipped = appdeliveries.SkippedOrder

// errorCode is a skipped order's reason as the API's error code.
func errorCode(err error) string {
	if code, _, ok := errs.CodeOf(err); ok {
		return code
	}
	return "INTERNAL"
}

func (h *Handler) ListDeliveryAssignments(c *gin.Context, params gendeliveries.ListDeliveryAssignmentsParams) {
	list, err := h.uc.Assignments.ForOrders(c.Request.Context(), uuidStrings(params.SalesOrderId))
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.DeliveryAssignmentListResponse{Data: toGenAssignments(list)})
}

func (h *Handler) AssignDeliveries(c *gin.Context) {
	var req gendeliveries.AssignDeliveriesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appdeliveries.AssignInput{SalesOrderIDs: uuidStrings(req.SalesOrderIds), CourierID: req.CourierId.String()}
	if req.DeliveryDate != nil {
		d := req.DeliveryDate.Time
		in.DeliveryDate = &d
	}
	res, err := h.uc.Assignments.Assign(c.Request.Context(), in)
	if mapError(c, err) != nil {
		return
	}
	var out gendeliveries.AssignDeliveriesResponse
	out.Data.Assigned = toGenAssignments(res.Assigned)
	out.Data.Skipped = toGenSkipped(res.Skipped)
	c.JSON(http.StatusOK, out)
}

func (h *Handler) UnassignDeliveries(c *gin.Context) {
	var req gendeliveries.UnassignDeliveriesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	skipped, err := h.uc.Assignments.Unassign(c.Request.Context(), uuidStrings(req.SalesOrderIds))
	if mapError(c, err) != nil {
		return
	}
	var out gendeliveries.UnassignDeliveriesResponse
	out.Data.Skipped = toGenSkipped(skipped)
	c.JSON(http.StatusOK, out)
}

func (h *Handler) UpdateDeliveryAssignment(c *gin.Context, salesOrderID openapi_types.UUID) {
	var req gendeliveries.UpdateDeliveryAssignmentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appdeliveries.UpdateAssignmentInput{ClearDistance: req.ClearDistance != nil && *req.ClearDistance}
	if req.DeliveryDate != nil {
		d := req.DeliveryDate.Time
		in.DeliveryDate = &d
	}
	if req.DistanceKm != nil {
		m := metersOf(*req.DistanceKm)
		in.DistanceMeters = &m
	}
	a, err := h.uc.Assignments.Update(c.Request.Context(), salesOrderID.String(), in)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, gendeliveries.DeliveryAssignmentResponse{Data: toGenAssignment(*a)})
}
