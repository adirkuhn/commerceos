// Package setup serves the set-up checklist API (api/setup).
package setup

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gensetup "github.com/adirkuhn/commerceos/api/setup"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appsetup "github.com/adirkuhn/commerceos/application/setup"
	"github.com/adirkuhn/commerceos/domain/setup"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	Get(ctx context.Context) (setup.Checklist, error)
	Dismiss(ctx context.Context) (setup.Checklist, error)
	Restore(ctx context.Context) (setup.Checklist, error)
	KeepModules(ctx context.Context) (setup.Checklist, error)
}

type Handler struct{ svc service }

func NewHandler(svc service) *Handler { return &Handler{svc: svc} }

var _ gensetup.ServerInterface = (*Handler)(nil)

// Register mounts the checklist routes on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	svc := appsetup.NewService(appsetup.Deps{
		DB: db, Store: repositories.NewSetupRepo(), Modules: repositories.NewModuleRepo(db),
		Profiles: repositories.NewCompanyProfileRepo(db), Settings: repositories.NewTenantSettingsRepo(db), Outbox: outbox,
	})
	gensetup.RegisterHandlers(rg, NewHandler(svc))
}

func (h *Handler) GetSetupChecklist(c *gin.Context)     { h.reply(c)(h.svc.Get(c.Request.Context())) }
func (h *Handler) DismissSetupChecklist(c *gin.Context) { h.reply(c)(h.svc.Dismiss(c.Request.Context())) }
func (h *Handler) RestoreSetupChecklist(c *gin.Context) { h.reply(c)(h.svc.Restore(c.Request.Context())) }
func (h *Handler) KeepSetupModules(c *gin.Context)      { h.reply(c)(h.svc.KeepModules(c.Request.Context())) }

func (h *Handler) reply(c *gin.Context) func(setup.Checklist, error) {
	return func(out setup.Checklist, err error) {
		switch {
		case errors.Is(err, setup.ErrAdminOnly):
			middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
		case err != nil:
			log.Printf("setup: %v", err)
			middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
		default:
			c.JSON(http.StatusOK, gensetup.SetupChecklistResponse{Data: toChecklist(out)})
		}
	}
}

func toChecklist(c setup.Checklist) *gensetup.SetupChecklist {
	items := make([]gensetup.SetupItem, 0, len(c.Items))
	for _, it := range c.Items {
		missing := it.Missing
		if missing == nil {
			missing = []string{}
		}
		items = append(items, gensetup.SetupItem{Step: gensetup.SetupStep(it.Step), Status: gensetup.SetupStatus(it.Status), Missing: missing})
	}
	return &gensetup.SetupChecklist{Items: items, Done: c.Done, Total: c.Total, Complete: c.Complete, DismissedAt: c.DismissedAt}
}
