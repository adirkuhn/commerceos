// Packing queue + session-lock plumbing, in its own file for the same reason
// as packing_handler.go: keeps handler.go from growing further.
package oms

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type markOrderPickedUC interface {
	Execute(ctx context.Context, salesOrderID string, actor omsDomain.LockActor) error
}

type listPackingQueueUC interface {
	Execute(ctx context.Context, page, perPage int, view omsDomain.QueueView, day omsDomain.QueueDay) (*appoms.ListQueueResult, error)
}

type listPickingQueueUC interface {
	Execute(ctx context.Context, page, perPage int, view omsDomain.QueueView, day omsDomain.QueueDay, search string) (*appoms.ListQueueResult, error)
}

// queueLister is one page of a queue; the picking queue's search is bound in.
type queueLister func(ctx context.Context, page, perPage int, view omsDomain.QueueView, day omsDomain.QueueDay) (*appoms.ListQueueResult, error)

// lockActorFrom maps the caller's JWT to who is asking for a session lock:
// super_admin/customer_owner/customer_admin may take over a lock someone
// else is actively holding (see domain/oms.SessionLock.CanTakeOver).
func lockActorFrom(claims *middleware.Claims) omsDomain.LockActor {
	if claims == nil {
		return omsDomain.LockActor{}
	}
	switch claims.Role {
	case middleware.RoleSuperAdmin, middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin:
		return omsDomain.LockActor{UserID: claims.UserID, IsAdmin: true}
	default:
		return omsDomain.LockActor{UserID: claims.UserID}
	}
}

func (h *Handler) ListPackingQueue(c *gin.Context, params genoms.ListPackingQueueParams) {
	h.respondWithQueue(c, h.listPackingQueue.Execute, params.Page, params.PerPage, (*string)(params.View), params.Date)
}

func (h *Handler) ListPickingQueue(c *gin.Context, params genoms.ListPickingQueueParams) {
	search := ""
	if params.Q != nil {
		search = *params.Q
	}
	list := func(ctx context.Context, page, perPage int, view omsDomain.QueueView, day omsDomain.QueueDay) (*appoms.ListQueueResult, error) {
		return h.listPickingQueue.Execute(ctx, page, perPage, view, day, search)
	}
	h.respondWithQueue(c, list, params.Page, params.PerPage, (*string)(params.View), params.Date)
}

func (h *Handler) respondWithQueue(c *gin.Context, list queueLister, pageParam, perPageParam *int, viewParam, dateParam *string) {
	page, perPage := 1, 20
	if pageParam != nil {
		page = *pageParam
	}
	if perPageParam != nil {
		perPage = *perPageParam
	}
	raw := ""
	if viewParam != nil {
		raw = *viewParam
	}
	view, err := omsDomain.ParseQueueView(raw)
	if err := mapError(c, err); err != nil {
		return
	}
	rawDay := ""
	if dateParam != nil {
		rawDay = *dateParam
	}
	day, err := omsDomain.ParseQueueDay(rawDay)
	if err := mapError(c, err); err != nil {
		return
	}
	result, err := list(c.Request.Context(), page, perPage, view, day)
	if err := mapError(c, err); err != nil {
		return
	}
	queued := make([]omsDomain.SalesOrder, len(result.Entries))
	for i, e := range result.Entries {
		queued[i] = e.Order
	}
	orders, ok := h.genSalesOrders(c, queued...)
	if !ok {
		return
	}
	entries := make([]genoms.QueueEntry, len(result.Entries))
	for i, e := range result.Entries {
		entries[i] = genoms.QueueEntry{SalesOrder: orders[i], Lock: toGenQueueLock(e.Lock), InPacking: e.InPacking}
	}
	resp := genoms.OrderQueue{Entries: entries, Total: result.Total}
	if result.Counts != nil {
		resp.Counts = &genoms.QueueTabCounts{Regular: result.Counts.Regular, Frozen: result.Counts.Frozen}
	}
	if result.Days != nil {
		days := make([]genoms.QueueDayCount, len(result.Days))
		for i, d := range result.Days {
			days[i] = genoms.QueueDayCount{Count: d.Count}
			if d.Date != nil {
				days[i].Date = &openapi_types.Date{Time: *d.Date}
			}
		}
		resp.Days = &days
	}
	if result.Day != nil {
		listed := result.Day.String()
		resp.Date = &listed
	}
	c.JSON(http.StatusOK, genoms.OrderQueueResponse{Data: &resp})
}

func toGenQueueLock(l *omsDomain.QueueLock) *genoms.QueueLock {
	if l == nil {
		return nil
	}
	return &genoms.QueueLock{Activity: genoms.QueueLockActivity(l.Activity), UserId: l.UserID, Since: l.Since}
}

// MarkOrderPicked is the picking module's list mode -- see
// appoms.MarkOrderPickedUseCase.
func (h *Handler) MarkOrderPicked(c *gin.Context, id genoms.Id) {
	if err := mapError(c, h.markOrderPicked.Execute(c.Request.Context(), id, lockActorFrom(middleware.ClaimsFromGin(c)))); err != nil {
		return
	}
	c.Status(http.StatusNoContent)
}
