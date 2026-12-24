// Package deliveries wires the deliveries API (see api/deliveries' doc
// comment) to its use cases.
package deliveries

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/openrouteservice"
	"github.com/adirkuhn/commerceos/infrastructure/pdok"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type getSettingsUC interface {
	Execute(ctx context.Context) (*deliveriesDomain.Settings, error)
}

type updateSettingsUC interface {
	Execute(ctx context.Context, in appdeliveries.UpdateSettingsInput) (*deliveriesDomain.Settings, error)
}

type listDayUC interface {
	Execute(ctx context.Context, date time.Time) (*deliveriesDomain.Day, error)
}

type couriersUC interface {
	List(ctx context.Context) ([]deliveriesDomain.Courier, error)
	Get(ctx context.Context, id string) (*deliveriesDomain.Courier, error)
	Create(ctx context.Context, in deliveriesDomain.CourierInput) (*deliveriesDomain.Courier, error)
	Update(ctx context.Context, id string, in deliveriesDomain.CourierInput) (*deliveriesDomain.Courier, error)
	Delete(ctx context.Context, id string) error
}

type assignmentsUC interface {
	Assign(ctx context.Context, in appdeliveries.AssignInput) (*appdeliveries.AssignResult, error)
	Unassign(ctx context.Context, salesOrderIDs []string) ([]appdeliveries.SkippedOrder, error)
	Update(ctx context.Context, salesOrderID string, in appdeliveries.UpdateAssignmentInput) (*deliveriesDomain.Assignment, error)
	ForOrders(ctx context.Context, salesOrderIDs []string) ([]deliveriesDomain.Assignment, error)
}

type payoutsUC interface {
	Statement(ctx context.Context, courierID string, from, to time.Time) (*deliveriesDomain.Statement, error)
	Create(ctx context.Context, in appdeliveries.CreatePayoutInput) (*deliveriesDomain.Payout, error)
	MarkPaid(ctx context.Context, id string, in deliveriesDomain.MarkPaidInput) (*deliveriesDomain.Payout, error)
	List(ctx context.Context, courierID string, page, perPage int) (*appdeliveries.PayoutList, error)
	Get(ctx context.Context, id string) (*deliveriesDomain.Payout, error)
	Void(ctx context.Context, id string) (*deliveriesDomain.Payout, error)
}

type payoutFilesUC interface {
	AddFile(ctx context.Context, payoutID string, up appdeliveries.FileUpload) (*deliveriesDomain.PayoutFile, error)
	OpenFile(ctx context.Context, payoutID, fileID string) (*appdeliveries.StoredFile, error)
	RemoveFile(ctx context.Context, payoutID, fileID string) error
}

// UseCases is every use case the handler calls.
type UseCases struct {
	GetSettings    getSettingsUC
	UpdateSettings updateSettingsUC
	ListDay        listDayUC
	Couriers       couriersUC
	Assignments    assignmentsUC
	Payouts        payoutsUC
	PayoutFiles    payoutFilesUC
	Routing        routingUC
	Routes         routesUC
}

type Handler struct{ uc UseCases }

func NewHandler(uc UseCases) *Handler { return &Handler{uc: uc} }

var _ gendeliveries.ServerInterface = (*Handler)(nil)

// Register wires the use cases on the real adapters.
// encryptionSecret decrypts the route planner key connected on the
// Integrations page (INTEGRATIONS_ENCRYPTION_SECRET); files keeps proofs of
// payment.
func Register(rg gin.IRouter, db *gorm.DB, outboxRepo outbox.Repository, encryptionSecret string, files deliveriesDomain.FileStorage) {
	settings := repositories.NewDeliverySettingsRepo(db)
	// Own-delivery methods come from the Shipping module's method mappings
	// (a method mapped to the internal provider), not the stored list.
	getSettings := appdeliveries.NewMappedSettingsUseCase(
		appdeliveries.NewGetSettingsUseCase(db, settings),
		appshipping.NewMappedOwnDeliveryMethods(db, repositories.NewMethodMappingRepo(db), repositories.NewShippingPreferencesRepo(db)),
	)
	salesOrders := repositories.NewSalesOrderRepo(db)
	getOrder := appoms.NewGetSalesOrderUseCase(db, salesOrders, repositories.NewSalesOrderLineItemRepo(db), repositories.NewSalesOrderPaymentRepo(db))
	couriers := repositories.NewCourierRepo(db)
	assignments := repositories.NewDeliveryAssignmentRepo(db)
	payouts := repositories.NewDeliveryPayoutRepo(db)
	listDay := appdeliveries.NewListDayUseCase(
		appoms.NewListSalesOrdersUseCase(db, salesOrders, repositories.NewTenantSettingsRepo(db)),
		getOrder, newCatalogCategories(db), getSettings,
	)
	routingKeys := routingKey{connections: repositories.NewConnectionRepo(db)}
	shop := shopAddress{resolver: appshipping.NewShipmentAddressResolver(repositories.NewShippingPreferencesRepo(db), repositories.NewCompanyProfileRepo(db))}
	gendeliveries.RegisterHandlers(rg, NewHandler(UseCases{
		GetSettings:    getSettings,
		UpdateSettings: appdeliveries.NewUpdateSettingsUseCase(db, settings, outboxRepo),
		ListDay:        listDay,
		Couriers:       appdeliveries.NewCouriersUseCase(db, couriers, assignments, outboxRepo, time.Now),
		Assignments:    appdeliveries.NewAssignmentsUseCase(db, getOrder, couriers, assignments, payouts, outboxRepo, time.Now),
		Payouts: appdeliveries.NewPayoutsUseCase(appdeliveries.PayoutsDeps{
			DB: db, Couriers: couriers, Assignments: assignments, Payouts: payouts,
			Customers: repositories.NewOrderCustomerReader(db), Outbox: outboxRepo, Now: time.Now,
		}),
		PayoutFiles: appdeliveries.NewPayoutFilesUseCase(db, payouts, payouts, files, outboxRepo, time.Now),
		Routing:     appdeliveries.NewRoutingUseCase(db, routingKeys, shop),
		Routes: appdeliveries.NewRoutesUseCase(db, listDay, assignments, payouts, routingKeys, shop,
			repositories.NewDeliveryPlacesRepo(db), pdok.NewClient(pdok.Config{}), openrouteservice.NewClient(openrouteservice.Config{}),
			outboxRepo, encryptionSecret, time.Now),
	}))
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, deliveriesDomain.ErrSettingsForbidden), errors.Is(err, deliveriesDomain.ErrCourierForbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.Is(err, deliveriesDomain.ErrRoutingNotConnected), errors.Is(err, deliveriesDomain.ErrRouteNoStart):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, deliveriesDomain.ErrRouteNeedsCourier):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, deliveriesDomain.ErrRoutingKeyInvalid), errors.Is(err, deliveriesDomain.ErrRoutingUnavailable):
		log.Printf("deliveries: route planner: %v", err)
		middleware.FailErr(c, http.StatusBadGateway, "BAD_GATEWAY", err)
	case errors.Is(err, deliveriesDomain.ErrCourierNotFound), errors.Is(err, deliveriesDomain.ErrAssignmentNotFound),
		errors.Is(err, deliveriesDomain.ErrPayoutNotFound), errors.Is(err, deliveriesDomain.ErrPayoutFileNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, deliveriesDomain.ErrCourierInUse), errors.Is(err, deliveriesDomain.ErrAssignmentPaid),
		errors.Is(err, deliveriesDomain.ErrPayoutAlreadyPaid), errors.Is(err, deliveriesDomain.ErrPayoutAlreadyVoided),
		errors.Is(err, deliveriesDomain.ErrPayoutNotOpen):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, deliveriesDomain.ErrCourierNameRequired), errors.Is(err, deliveriesDomain.ErrCourierInvalidKind),
		errors.Is(err, deliveriesDomain.ErrCourierInvalidVAT), errors.Is(err, deliveriesDomain.ErrCourierInvalidCurrency),
		errors.Is(err, deliveriesDomain.ErrCourierInvalidRate), errors.Is(err, deliveriesDomain.ErrAssignmentInvalidDistance),
		errors.Is(err, deliveriesDomain.ErrAssignmentCourierArchived), errors.Is(err, deliveriesDomain.ErrPayoutEmpty),
		errors.Is(err, deliveriesDomain.ErrPayoutNeedsKm), errors.Is(err, deliveriesDomain.ErrPayoutOrderNotInPeriod),
		errors.Is(err, deliveriesDomain.ErrPayoutPaidOnRequired), errors.Is(err, deliveriesDomain.ErrPayoutFileType):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, deliveriesDomain.ErrPayoutFileTooBig):
		middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", err)
	default:
		log.Printf("deliveries: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
