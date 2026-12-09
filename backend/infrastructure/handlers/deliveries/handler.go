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
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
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

// UseCases is every use case the handler calls.
type UseCases struct {
	GetSettings    getSettingsUC
	UpdateSettings updateSettingsUC
	ListDay        listDayUC
}

type Handler struct{ uc UseCases }

func NewHandler(uc UseCases) *Handler { return &Handler{uc: uc} }

var _ gendeliveries.ServerInterface = (*Handler)(nil)

// Register wires the use cases on the real adapters.
func Register(rg gin.IRouter, db *gorm.DB, outboxRepo outbox.Repository) {
	settings := repositories.NewDeliverySettingsRepo(db)
	getSettings := appdeliveries.NewGetSettingsUseCase(db, settings)
	salesOrders := repositories.NewSalesOrderRepo(db)
	gendeliveries.RegisterHandlers(rg, NewHandler(UseCases{
		GetSettings:    getSettings,
		UpdateSettings: appdeliveries.NewUpdateSettingsUseCase(db, settings, outboxRepo),
		ListDay: appdeliveries.NewListDayUseCase(
			appoms.NewListSalesOrdersUseCase(db, salesOrders, repositories.NewTenantSettingsRepo(db)),
			appoms.NewGetSalesOrderUseCase(db, salesOrders, repositories.NewSalesOrderLineItemRepo(db), repositories.NewSalesOrderPaymentRepo(db)),
			newCatalogCategories(db), getSettings,
		),
	}))
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, deliveriesDomain.ErrSettingsForbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	default:
		log.Printf("deliveries: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
