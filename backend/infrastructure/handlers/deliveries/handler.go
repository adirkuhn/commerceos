// Package deliveries wires the deliveries API (see api/deliveries' doc
// comment) to its use cases.
package deliveries

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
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

// UseCases is every use case the handler calls.
type UseCases struct {
	GetSettings    getSettingsUC
	UpdateSettings updateSettingsUC
}

type Handler struct{ uc UseCases }

func NewHandler(uc UseCases) *Handler { return &Handler{uc: uc} }

var _ gendeliveries.ServerInterface = (*Handler)(nil)

// Register wires the use cases on the real adapters.
func Register(rg gin.IRouter, db *gorm.DB, outboxRepo outbox.Repository) {
	settings := repositories.NewDeliverySettingsRepo(db)
	gendeliveries.RegisterHandlers(rg, NewHandler(UseCases{
		GetSettings:    appdeliveries.NewGetSettingsUseCase(db, settings),
		UpdateSettings: appdeliveries.NewUpdateSettingsUseCase(db, settings, outboxRepo),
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
