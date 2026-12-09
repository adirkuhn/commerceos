package middleware

import (
	"context"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ModuleChecker answers whether a module is on for the tenant in ctx.
type ModuleChecker interface {
	Enabled(ctx context.Context, id settingsDomain.Module) (bool, error)
}

// RequireModule answers 404 MODULE_OFF when the shop turned the module
// off, as if its routes did not exist. Calls without a tenant (super
// admin across tenants) pass. Register after JWT, which sets the tenant.
func RequireModule(modules ModuleChecker, id settingsDomain.Module) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if tenant.IDFromContext(ctx) == "" {
			c.Next()
			return
		}
		on, err := modules.Enabled(ctx, id)
		if err != nil {
			log.Printf("middleware: module %s: %v", id, err)
			Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
			return
		}
		if !on {
			Fail(c, http.StatusNotFound, "MODULE_OFF", "this module is turned off for the shop")
			return
		}
		c.Next()
	}
}
