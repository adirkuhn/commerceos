// Package routeplanner wires the route planner integration API (see
// api/routeplanner's doc comment) to its use cases.
package routeplanner

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genrouteplanner "github.com/adirkuhn/commerceos/api/routeplanner"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/openrouteservice"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type connectUC interface {
	Execute(ctx context.Context, apiKey string) (*integrationsDomain.Connection, error)
}

type testUC interface {
	Execute(ctx context.Context, id string) (*integrationsDomain.Connection, error)
}

type Handler struct {
	connect connectUC
	test    testUC
}

func NewHandler(connect connectUC, test testUC) *Handler { return &Handler{connect: connect, test: test} }

var _ genrouteplanner.ServerInterface = (*Handler)(nil)

// Register wires the use cases on the real adapters; rg must already be
// limited to owners and admins.
func Register(rg gin.IRouter, db *gorm.DB, outboxRepo outbox.Repository, encryptionSecret string) {
	connRepo := repositories.NewConnectionRepo(db)
	planner := openrouteservice.NewClient(openrouteservice.Config{})
	genrouteplanner.RegisterHandlers(rg, NewHandler(
		appintegrations.NewConnectOpenRouteServiceUseCase(db, connRepo, planner, outboxRepo, encryptionSecret),
		appintegrations.NewTestOpenRouteServiceUseCase(db, connRepo, planner, outboxRepo, encryptionSecret),
	))
}

func (h *Handler) ConnectOpenRouteService(c *gin.Context) {
	var req genrouteplanner.ConnectOpenRouteServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	conn, err := h.connect.Execute(c.Request.Context(), req.ApiKey)
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, toGenConnection(conn))
}

func (h *Handler) TestOpenRouteService(c *gin.Context, id string) {
	conn, err := h.test.Execute(c.Request.Context(), id)
	if mapError(c, err) != nil {
		return
	}
	middleware.OK(c, toGenConnection(conn))
}

func toGenConnection(conn *integrationsDomain.Connection) genrouteplanner.Connection {
	return genrouteplanner.Connection{Id: conn.ID, Provider: string(conn.Provider), Status: string(conn.Status), CreatedAt: conn.CreatedAt}
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, integrationsDomain.ErrConnectionNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, integrationsDomain.ErrOpenRouteServiceKeyRequired), errors.Is(err, integrationsDomain.ErrOpenRouteServiceKeyInvalid),
		errors.Is(err, integrationsDomain.ErrNotOpenRouteService):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrConnectionTestFailed):
		middleware.FailErr(c, http.StatusBadGateway, "UPSTREAM_ERROR", err)
	default:
		log.Printf("routeplanner: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
