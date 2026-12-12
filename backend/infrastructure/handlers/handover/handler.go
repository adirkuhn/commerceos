// Package handover wires the handover API (see api/handover's doc
// comment) to its use cases.
package handover

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genhandover "github.com/adirkuhn/commerceos/api/handover"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	"github.com/adirkuhn/commerceos/domain/outbox"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type readyUC interface {
	Execute(ctx context.Context, in appshipping.ListHandoverReadyInput) (*appshipping.ListHandoverReadyResult, error)
}

type scanUC interface {
	Execute(ctx context.Context, handler, code string) (*shippingDomain.HandoverPackage, error)
}

type confirmUC interface {
	Execute(ctx context.Context, in appshipping.ConfirmHandoverInput) (*shippingDomain.Handover, error)
}

type listUC interface {
	Execute(ctx context.Context, since time.Time, handler string) ([]shippingDomain.Handover, error)
}

// UseCases is every use case the handler calls.
type UseCases struct {
	Ready   readyUC
	Scan    scanUC
	Confirm confirmUC
	List    listUC
}

type Handler struct{ uc UseCases }

func NewHandler(uc UseCases) *Handler { return &Handler{uc: uc} }

var _ genhandover.ServerInterface = (*Handler)(nil)

// StaffRoles may hand packages over: everyone who may pack.
var StaffRoles = []middleware.Role{middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleCustomerUser, middleware.RoleSuperAdmin}

// Register wires the use cases on the real adapters.
func Register(rg gin.IRouter, db *gorm.DB, outboxRepo outbox.Repository) {
	reader := repositories.NewHandoverPackageReader(db)
	repo := repositories.NewHandoverRepo(db)
	genhandover.RegisterHandlers(rg, NewHandler(UseCases{
		Ready:   appshipping.NewListHandoverReadyUseCase(db, reader),
		Scan:    appshipping.NewScanHandoverPackageUseCase(db, reader),
		Confirm: appshipping.NewConfirmHandoverUseCase(db, reader, repo, outboxRepo),
		List:    appshipping.NewListHandoversUseCase(db, repo),
	}))
}

func (h *Handler) ListHandoverReady(c *gin.Context, params genhandover.ListHandoverReadyParams) {
	in := appshipping.ListHandoverReadyInput{Handler: params.Handler}
	if params.Q != nil {
		in.Search = *params.Q
	}
	if params.Page != nil {
		in.Page = *params.Page
	}
	if params.PerPage != nil {
		in.PerPage = *params.PerPage
	}
	res, err := h.uc.Ready.Execute(c.Request.Context(), in)
	if mapError(c, err) != nil {
		return
	}
	out := make([]genhandover.HandoverPackage, 0, len(res.Packages))
	for _, p := range res.Packages {
		out = append(out, packageOut(p))
	}
	c.JSON(http.StatusOK, genhandover.HandoverPackageListResponse{Data: out,
		Meta: genhandover.PageMeta{Total: res.Total, Page: res.Page, PerPage: res.PerPage}})
}

func (h *Handler) ScanHandoverPackage(c *gin.Context) {
	var req genhandover.HandoverScanInput
	if !bind(c, &req) {
		return
	}
	p, err := h.uc.Scan.Execute(c.Request.Context(), req.Handler, req.Code)
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusOK, genhandover.HandoverPackageResponse{Data: packageOut(*p)})
}

func (h *Handler) ConfirmHandover(c *gin.Context) {
	var req genhandover.HandoverInput
	if !bind(c, &req) {
		return
	}
	ids := make([]string, len(req.ShipmentIds))
	for i, id := range req.ShipmentIds {
		ids[i] = id.String()
	}
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	ho, err := h.uc.Confirm.Execute(c.Request.Context(), appshipping.ConfirmHandoverInput{Handler: req.Handler, ShipmentIDs: ids, UserID: userID})
	if mapError(c, err) != nil {
		return
	}
	c.JSON(http.StatusCreated, genhandover.HandoverResponse{Data: handoverOut(*ho)})
}

func (h *Handler) ListHandovers(c *gin.Context, params genhandover.ListHandoversParams) {
	handler := ""
	if params.Handler != nil {
		handler = *params.Handler
	}
	list, err := h.uc.List.Execute(c.Request.Context(), params.Since, handler)
	if mapError(c, err) != nil {
		return
	}
	out := make([]genhandover.Handover, 0, len(list))
	for _, ho := range list {
		out = append(out, handoverOut(ho))
	}
	c.JSON(http.StatusOK, genhandover.HandoverListResponse{Data: out})
}

func bind(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return false
	}
	return true
}

func packageOut(p shippingDomain.HandoverPackage) genhandover.HandoverPackage {
	out := genhandover.HandoverPackage{ShipmentId: toUUID(p.ShipmentID), SalesOrderId: toUUID(p.SalesOrderID), OrderNumber: p.OrderNumber,
		Barcode: p.Barcode, Carrier: int(p.Carrier), RecipientName: p.RecipientName, PostalCode: p.PostalCode, City: p.City}
	if !p.PackedAt.IsZero() {
		at := p.PackedAt
		out.PackedAt = &at
	}
	if p.CourierID != "" {
		id := p.CourierID
		out.CourierId = &id
	}
	return out
}

func handoverOut(h shippingDomain.Handover) genhandover.Handover {
	items := make([]genhandover.HandoverItem, 0, len(h.Items))
	for _, it := range h.Items {
		items = append(items, genhandover.HandoverItem{ShipmentId: toUUID(it.ShipmentID), SalesOrderId: toUUID(it.SalesOrderID), OrderNumber: it.OrderNumber,
			Barcode: it.Barcode, RecipientName: it.RecipientName, PostalCode: it.PostalCode, City: it.City})
	}
	return genhandover.Handover{Id: toUUID(h.ID), Handler: h.Handler.String(), CreatedBy: h.CreatedBy, CreatedAt: h.CreatedAt, Items: items}
}

// toUUID turns a stored id (a uuid column) into the API's uuid; a value
// that isn't one is logged and sent as the nil uuid.
func toUUID(id string) openapi_types.UUID {
	u, err := uuid.Parse(id)
	if err != nil {
		log.Printf("handover: stored id %q is not a uuid", id)
	}
	return u
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, shippingDomain.ErrHandoverPackageNotFound), errors.Is(err, shippingDomain.ErrHandoverNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, shippingDomain.ErrHandoverAlreadyHandedOver):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, shippingDomain.ErrHandoverHandlerInvalid), errors.Is(err, shippingDomain.ErrHandoverEmpty),
		errors.Is(err, shippingDomain.ErrHandoverWrongCarrier), errors.Is(err, shippingDomain.ErrHandoverOtherCourier),
		errors.Is(err, shippingDomain.ErrHandoverNotPacked), errors.Is(err, shippingDomain.ErrHandoverOrderCancelled),
		errors.Is(err, shippingDomain.ErrHandoverAmbiguousCode):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("handover: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
