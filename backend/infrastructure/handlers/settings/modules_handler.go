package settings

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	gensettings "github.com/adirkuhn/commerceos/api/settings"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type listModulesUC interface {
	Execute(ctx context.Context) ([]settingsDomain.ModuleState, error)
}
type updateModuleUC interface {
	Execute(ctx context.Context, module string, enabled bool) ([]settingsDomain.ModuleState, error)
}

// ModulesHandler serves /settings/modules. Read by every role (the menu
// follows it); writes are guarded by RequireRoleForWrites on the settings
// route group.
type ModulesHandler struct {
	list   listModulesUC
	update updateModuleUC
}

func NewModulesHandler(list listModulesUC, update updateModuleUC) *ModulesHandler {
	return &ModulesHandler{list: list, update: update}
}

func (h *ModulesHandler) ListModules(c *gin.Context) {
	list, err := h.list.Execute(c.Request.Context())
	if err != nil {
		failModules(c, err)
		return
	}
	writeModules(c, list)
}

func (h *ModulesHandler) UpdateModule(c *gin.Context, module string) {
	var req gensettings.UpdateModuleJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "INVALID_REQUEST", err)
		return
	}
	list, err := h.update.Execute(c.Request.Context(), module, req.Enabled)
	if err != nil {
		failModules(c, err)
		return
	}
	writeModules(c, list)
}

func writeModules(c *gin.Context, list []settingsDomain.ModuleState) {
	out := make([]gensettings.Module, 0, len(list))
	for _, m := range list {
		out = append(out, gensettings.Module{
			Id: gensettings.ModuleId(m.ID), Enabled: m.Enabled,
			Requires: moduleIDs(m.Requires), NeededBy: moduleIDs(settingsDomain.NeededBy(m.ID)),
		})
	}
	c.JSON(http.StatusOK, gensettings.ModuleListResponse{Data: &out})
}

func failModules(c *gin.Context, err error) {
	switch {
	case errors.Is(err, settingsDomain.ErrUnknownModule):
		middleware.FailErr(c, http.StatusNotFound, "MODULE_UNKNOWN", err)
	case errors.Is(err, settingsDomain.ErrModuleRequirementOff),
		errors.Is(err, settingsDomain.ErrModuleInUse):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("settings: modules: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}

// moduleIDs is never nil, so the JSON is always a list.
func moduleIDs(ids []settingsDomain.Module) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	return out
}
